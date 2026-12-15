import { expect, type Page, type Response } from '@playwright/test';
import {
  createMockClusterUsageResponse,
  createMockStreamResponse,
  createMockStreamResponseNoEnd,
  createMockStreamResponseWithError,
  createMockUserUsageResponse,
  mockPayload,
  mockTroubleshootingProblems,
  SECOND_PROVIDER_NAME,
  type MockStreamPayload,
  type MockTroubleshootingProblem
} from './aiChatbotMocks';

export type ChatRequestCapture = {
  body?: { conversation_id?: string; interaction_mode?: string; query?: string };
  method?: string;
  provider?: string;
  status?: number;
  url?: string;
};

const SSE_HEADERS = { 'Content-Type': 'text/event-stream' };

function providerFromChatUrl(url: string): string | undefined {
  const match = url.match(/\/api\/chat\/([^/]+)\//);
  return match?.[1];
}

/**
 * Route POST chat AI endpoints with an SSE mock body.
 * Optional `capture` records the last matching request for conversation_id / provider assertions.
 */
export async function mockChatAiResponse(
  page: Page,
  payload: MockStreamPayload = mockPayload,
  options: {
    capture?: ChatRequestCapture;
    status?: number;
    streamBody?: string;
    urlPattern?: string | RegExp;
    /** Delays the mocked SSE fulfillment to simulate a slow streaming response. */
    fulfillDelayMs?: number;
  } = {}
): Promise<void> {
  const urlPattern = options.urlPattern ?? '**/api/chat/**/ai';
  // Replace any prior handler for this pattern so repeated sendMessage/mocks do not stack.
  await page.unroute(urlPattern);
  await page.route(urlPattern, async route => {
    const request = route.request();
    if (request.method() !== 'POST') {
      await route.continue();
      return;
    }

    const url = request.url();
    let body: ChatRequestCapture['body'];
    try {
      body = request.postDataJSON() as ChatRequestCapture['body'];
    } catch {
      body = undefined;
    }

    if (options.capture) {
      options.capture.body = body;
      options.capture.method = request.method();
      options.capture.provider = providerFromChatUrl(url);
      options.capture.url = url;
      options.capture.status = options.status ?? 200;
    }

    if (options.status !== undefined && options.status !== 200) {
      await route.fulfill({ status: options.status, json: {} });
      return;
    }

    if (options.fulfillDelayMs) {
      await new Promise(resolve => setTimeout(resolve, options.fulfillDelayMs));
    }
    await route.fulfill({
      status: 200,
      headers: SSE_HEADERS,
      body: options.streamBody ?? createMockStreamResponse(payload)
    });
  });
}

export async function mockChatAiStreamNoEnd(page: Page, payload: MockStreamPayload): Promise<void> {
  await mockChatAiResponse(page, payload, { streamBody: createMockStreamResponseNoEnd(payload) });
}

export async function mockChatAiStreamError(page: Page, errorMessage: string): Promise<void> {
  await mockChatAiResponse(
    page,
    {},
    {
      streamBody: createMockStreamResponseWithError(errorMessage)
    }
  );
}

export async function mockChatAiServerError(page: Page): Promise<void> {
  await mockChatAiResponse(page, {}, { status: 500 });
}

/**
 * Inject a second AI provider into `/api/config` before navigation so Redux loads both providers.
 */
export async function injectSecondAiProviderInConfig(page: Page, providerName = SECOND_PROVIDER_NAME): Promise<void> {
  await page.route('**/api/config', async route => {
    const response = await route.fetch();
    const body = await response.json();
    const chat = body.ai?.chat;
    if (!chat?.providers?.length) {
      await route.fulfill({ response, json: body });
      return;
    }
    if (chat.providers.some((p: { name: string }) => p.name === providerName)) {
      await route.fulfill({ response, json: body });
      return;
    }

    const first = chat.providers[0];
    const models =
      Array.isArray(first.models) && first.models.length > 0
        ? first.models
        : [{ name: 'test-model', model: 'test-model', description: 'test-model' }];

    chat.providers = [
      ...chat.providers,
      {
        name: providerName,
        description: first.description ?? 'Second test provider',
        defaultModel: models[0].name,
        models
      }
    ];
    await route.fulfill({ response, json: body });
  });
}

/**
 * Mocks /api/config so the AI chatbot is not allowed for the user (ai.chat.allowed = false).
 * The config is fetched during bootstrap, so register before (re)loading the page.
 */
export async function mockChatbotNotAllowed(page: Page): Promise<void> {
  await page.route('**/api/config', async route => {
    const response = await route.fetch();
    const body = await response.json();
    if (body.ai?.chat) {
      body.ai.chat.allowed = false;
    }
    await route.fulfill({ response, json: body });
  });
}

export async function waitForChatAiPost(page: Page, timeout = 15_000): Promise<Response> {
  return page.waitForResponse(
    response =>
      response.url().includes('/api/chat/') && response.url().endsWith('/ai') && response.request().method() === 'POST',
    { timeout }
  );
}

export async function mockDestinationRuleCreate(page: Page, capture?: ChatRequestCapture): Promise<void> {
  await page.route('**/api/namespaces/bookinfo/istio/networking.istio.io/v1/DestinationRule', async route => {
    if (route.request().method() !== 'POST') {
      await route.continue();
      return;
    }
    if (capture) {
      capture.method = route.request().method();
      capture.status = 200;
      capture.url = route.request().url();
    }
    await route.fulfill({ status: 200, json: {} });
  });
}

export async function expectIstioYamlApply(
  page: Page,
  method: 'POST' | 'PATCH' | 'DELETE',
  urlSubstring: string
): Promise<void> {
  const response = await page.waitForResponse(
    res => res.request().method() === method && res.url().includes(urlSubstring) && res.status() === 200,
    { timeout: 15_000 }
  );
  expect(response.request().method()).toBe(method);
  expect(response.status()).toBe(200);
}

export type AiDashboardFeatureFlags = {
  aiEnabled: boolean;
  chatAllowed: boolean;
  chatEnabled: boolean;
  consumptionAllowed: boolean;
  consumptionEnabled: boolean;
};

export async function mockTroubleshootingScan(
  page: Page,
  problems: MockTroubleshootingProblem[] = mockTroubleshootingProblems
): Promise<void> {
  await page.unroute('**/api/ai/troubleshooting');
  await page.route('**/api/ai/troubleshooting', async route => {
    if (route.request().method() !== 'POST') {
      await route.continue();
      return;
    }
    await route.fulfill({ status: 200, json: problems });
  });
}

/** Rewrites `/api/config` so Overview/nav honor `troubleshootingEnabled`. */
export async function mockTroubleshootingEnabled(page: Page, enabled: boolean): Promise<void> {
  await page.unroute('**/api/config');
  await page.route('**/api/config', async route => {
    const response = await route.fetch();
    const body = await response.json();
    body.troubleshootingEnabled = enabled;
    await route.fulfill({ response, json: body });
  });
}

export type AiUsageApiCapture = {
  clusterRequests: Array<{ from?: string; limit?: string; request?: string; since?: string; window?: string }>;
  userRequests: Array<{ request?: string }>;
};

export async function mockAiUsageApis(
  page: Page,
  options: { capture?: AiUsageApiCapture; populated?: boolean } = {}
): Promise<void> {
  const populated = options.populated ?? false;

  await page.unroute('**/api/ai/usage**');
  await page.route('**/api/ai/usage**', async route => {
    const url = new URL(route.request().url());
    const requestKind = url.searchParams.get('request') ?? 'all';

    if (url.pathname.includes('/api/ai/usage/user')) {
      options.capture?.userRequests.push({ request: requestKind });
      await route.fulfill({
        status: 200,
        json: populated
          ? createMockUserUsageResponse(requestKind)
          : {
              budget: { has_budget: false },
              currentPeriod: {
                summary: { byModel: [], byProvider: [] },
                timeSeries: { window: 'weekly', step: '3600', series: [] },
                tokenUnit: 'millions'
              },
              metrics: {
                summary: { byModel: [], byProvider: [] },
                timeSeries: { window: 'weekly', step: 'weekly', series: [] },
                tokenUnit: 'millions'
              },
              session: []
            }
      });
      return;
    }

    const windowParam = url.searchParams.get('window') ?? 'weekly';
    const limitParam = url.searchParams.get('limit') ?? '5';
    options.capture?.clusterRequests.push({
      from: url.searchParams.get('from') ?? undefined,
      limit: limitParam,
      request: requestKind,
      since: url.searchParams.get('since') ?? undefined,
      window: windowParam
    });
    await route.fulfill({
      status: 200,
      json: populated
        ? createMockClusterUsageResponse({
            limit: parseInt(limitParam, 10) || 5,
            requestKind,
            window: windowParam
          })
        : {
            summary: { byModel: [], byProvider: [] },
            timeSeries: { series: [], step: windowParam, window: windowParam },
            tokenUnit: 'millions',
            topSummary: { topModels: [], topUsers: [] }
          }
    });
  });
}

export async function mockAiDashboardApis(
  page: Page,
  flags: AiDashboardFeatureFlags,
  options: { capture?: AiUsageApiCapture; populatedUsage?: boolean } = {}
): Promise<void> {
  await mockTroubleshootingScan(page, mockTroubleshootingProblems);
  await mockAiUsageApis(page, { capture: options.capture, populated: options.populatedUsage });

  await page.unroute('**/api/config');
  await page.route('**/api/config', async route => {
    const response = await route.fetch();
    const body = await response.json();
    const chat = body.ai?.chat ?? {};
    let providers = flags.chatEnabled ? (chat.providers ?? []) : [];
    let defaultProvider = flags.chatEnabled ? (chat.defaultProvider ?? '') : '';
    // The chatbot UI needs a provider to render its message bar. Inject one when the
    // backend config has none (e.g. clusters deployed without chat_ai), so the mocked
    // flags alone control chatbot visibility.
    if (flags.chatEnabled && providers.length === 0) {
      providers = [
        {
          name: 'test-provider',
          description: 'Test provider',
          defaultModel: 'test-model',
          models: [{ name: 'test-model', model: 'test-model', description: 'test-model' }]
        }
      ];
      defaultProvider = 'test-provider';
    }
    body.ai = {
      ...(body.ai ?? {}),
      enabled: flags.aiEnabled,
      chat: {
        ...chat,
        allowed: flags.chatAllowed,
        enabled: flags.chatEnabled,
        providers,
        defaultProvider
      },
      consumption: {
        enabled: flags.consumptionEnabled,
        allowed: flags.consumptionAllowed
      }
    };
    await route.fulfill({ response, json: body });
  });
}
