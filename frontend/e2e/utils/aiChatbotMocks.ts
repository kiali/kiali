export const mockPayload = {
  answer:
    "Of course. I've just surfaced the relevant documentation for you in the UI.\n\nIn a nutshell, a **VirtualService** is an Istio configuration resource that defines the rules for how requests are routed to services within the service mesh.",
  referenced_docs: [
    {
      doc_title: 'Configuring Request Timeouts',
      doc_url: 'https://istio.io/latest/docs/tasks/traffic-management/request-timeouts/'
    },
    {
      doc_title: 'Istio Traffic Shifting (Canary Rollouts)',
      doc_url: 'https://istio.io/latest/docs/tasks/traffic-management/traffic-shifting/'
    }
  ]
};

export const singleActionPayload = {
  actions: [
    {
      title: 'View services List',
      kind: 'navigation',
      payload: '/services?namespaces=bookinfo'
    }
  ],
  answer: "I'm taking you to the services list for the bookinfo namespace now.\n"
};

export const multipleActionsPayload = {
  actions: [
    {
      title: 'View services List',
      kind: 'navigation',
      payload: '/services?namespaces=bookinfo'
    },
    {
      title: 'View services List mocked',
      kind: 'navigation',
      payload: '/services?namespaces=bookinfo'
    }
  ],
  answer: "I'm taking you to the services list for the bookinfo namespace now.\n"
};

export const autoNavigatePayload = {
  actions: [
    {
      title: 'View services List',
      kind: 'navigation',
      payload: '/services?namespaces=bookinfo'
    }
  ],
  answer: 'Sure, I can navigate you to the services in the bookinfo namespace.'
};

/** Payload used to test stream cancellation — no `end` event keeps isStreaming:true. */
export const cancelledStreamPayload = {
  answer: 'This response is being streamed and will be cancelled.'
};

export type MockToolCall = { args?: Record<string, unknown>; id: string; name: string };
export type MockToolResult = { content: string; id: string; status: string };

export type MockStreamPayload = {
  actions?: unknown[];
  answer?: string;
  referenced_docs?: unknown[];
  toolCalls?: MockToolCall[];
  toolResults?: MockToolResult[];
};

/**
 * Like createMockStreamResponse but omits the `end` event.
 * Leaves the chat entry with isStreaming:true after the body is consumed so the stop button stays visible.
 */
export function createMockStreamResponseNoEnd(payload: MockStreamPayload): string {
  let stream = '';
  stream += `data: ${JSON.stringify({ event: 'start', data: { conversation_id: 'mock-conv-id' } })}\n\n`;
  if (payload.answer) {
    const tokens = payload.answer.match(/(\S+|\s+)/g) || [];
    tokens.forEach((token: string, i: number) => {
      stream += `data: ${JSON.stringify({ event: 'token', data: { ID: i, token: token } })}\n\n`;
    });
  }
  return stream;
}

export function createMockStreamResponse(payload: MockStreamPayload): string {
  let stream = '';
  stream += `data: ${JSON.stringify({ event: 'start', data: { conversation_id: 'mock-conv-id' } })}\n\n`;

  if (payload.toolCalls) {
    for (const call of payload.toolCalls) {
      stream += `data: ${JSON.stringify({
        event: 'tool_call',
        data: { args: call.args ?? {}, id: call.id, name: call.name, type: 'tool_call' }
      })}\n\n`;
    }
  }

  if (payload.toolResults) {
    for (const result of payload.toolResults) {
      stream += `data: ${JSON.stringify({
        event: 'tool_result',
        data: { content: result.content, id: result.id, round: 1, status: result.status, type: 'tool_result' }
      })}\n\n`;
    }
  }

  if (payload.answer) {
    const tokens = payload.answer.match(/(\S+|\s+)/g) || [];
    tokens.forEach((token: string, i: number) => {
      stream += `data: ${JSON.stringify({ event: 'token', data: { ID: i, token: token } })}\n\n`;
    });
  }

  stream += `data: ${JSON.stringify({
    event: 'end',
    data: {
      actions: payload.actions || [],
      referenced_documents: payload.referenced_docs || [],
      truncated: false
    }
  })}\n\n`;

  return stream;
}

// The applied test payloads use a synthetic (RFC 2606 reserved) host so the VS these tests
// create/patch/apply never routes to — or merges with — the live bookinfo 'reviews' service.
const virtualServiceYamlCreate = `apiVersion: networking.istio.io/v1
kind: VirtualService
metadata:
  name: vs-ai-pw
  namespace: bookinfo
spec:
  hosts:
    - vs-ai-pw.invalid
  http:
    - route:
        - destination:
            host: vs-ai-pw.invalid
`;

const virtualServiceYamlPatch = `apiVersion: networking.istio.io/v1
kind: VirtualService
metadata:
  name: vs-ai-pw
  namespace: bookinfo
spec:
  hosts:
    - vs-ai-pw.invalid
  http:
    - timeout: 2s
      route:
        - destination:
            host: vs-ai-pw.invalid
`;

const virtualServiceYamlDelete = `apiVersion: networking.istio.io/v1
kind: VirtualService
metadata:
  name: vs-ai-pw
  namespace: bookinfo
spec:
  hosts:
    - vs-ai-pw.invalid
`;

const destinationRuleYaml = `apiVersion: networking.istio.io/v1
kind: DestinationRule
metadata:
  name: reviews
  namespace: bookinfo
spec:
  host: reviews
  subsets:
  - name: v1
    labels:
      version: v1
  - name: v2
    labels:
      version: v2
`;

const virtualServiceYaml = `apiVersion: networking.istio.io/v1
kind: VirtualService
metadata:
  name: reviews
  namespace: bookinfo
spec:
  hosts:
  - reviews
  http:
  - route:
    - destination:
        host: reviews
        subset: v1
      weight: 80
    - destination:
        host: reviews
        subset: v2
      weight: 20
`;

export const multiFileActionsPayload = {
  answer: 'Here is the configuration to apply traffic shifting for the reviews service.',
  actions: [
    {
      kind: 'file',
      title: 'Preview of files to create',
      fileName: 'dr_reviews.yaml',
      operation: 'create',
      namespace: 'bookinfo',
      group: 'networking.istio.io',
      version: 'v1',
      kindName: 'DestinationRule',
      object: 'reviews',
      payload: destinationRuleYaml
    },
    {
      kind: 'file',
      title: 'Preview of files to create',
      fileName: 'vs_reviews.yaml',
      operation: 'create',
      namespace: 'bookinfo',
      group: 'networking.istio.io',
      version: 'v1',
      kindName: 'VirtualService',
      object: 'reviews',
      payload: virtualServiceYaml
    }
  ]
};

export const fileCreateYamlPayload = {
  answer: 'Here is a VirtualService you can create in bookinfo.',
  actions: [
    {
      kind: 'file',
      title: 'Create VirtualService',
      fileName: 'vs-ai-pw.yaml',
      operation: 'create',
      namespace: 'bookinfo',
      group: 'networking.istio.io',
      version: 'v1',
      kindName: 'VirtualService',
      object: 'vs-ai-pw',
      payload: virtualServiceYamlCreate
    }
  ]
};

export const filePatchYamlPayload = {
  answer: 'Apply this patch to the existing VirtualService.',
  actions: [
    {
      kind: 'file',
      title: 'Patch VirtualService',
      fileName: 'vs-ai-pw.yaml',
      operation: 'patch',
      namespace: 'bookinfo',
      group: 'networking.istio.io',
      version: 'v1',
      kindName: 'VirtualService',
      object: 'vs-ai-pw',
      payload: virtualServiceYamlPatch
    }
  ]
};

export const fileDeleteYamlPayload = {
  answer: 'Confirm deletion of this VirtualService.',
  actions: [
    {
      kind: 'file',
      title: 'Delete VirtualService',
      fileName: 'vs-ai-pw.yaml',
      operation: 'delete',
      namespace: 'bookinfo',
      group: 'networking.istio.io',
      version: 'v1',
      kindName: 'VirtualService',
      object: 'vs-ai-pw',
      payload: virtualServiceYamlDelete
    }
  ]
};

/** Only tool_call — no tool_result — so the tool stays in isRunning:true state. */
export const toolRunningPayload = {
  toolCalls: [{ name: 'get_mesh_status', id: 'tc-running-1', args: {} }]
};

/** tool_call + successful tool_result (no args). */
export const toolSuccessPayload = {
  toolCalls: [{ name: 'get_mesh_status', id: 'tc-success-1', args: {} }],
  toolResults: [{ id: 'tc-success-1', content: '{"status":"Healthy"}', status: 'success' }],
  answer: 'Your mesh is healthy.'
};

/** tool_call + error tool_result. */
export const toolErrorPayload = {
  toolCalls: [{ name: 'get_logs', id: 'tc-error-1', args: {} }],
  toolResults: [{ id: 'tc-error-1', content: 'Error fetching logs: permission denied', status: 'error' }],
  answer: 'I encountered an error fetching the logs.'
};

/** tool_call with arguments + successful tool_result. */
export const toolWithArgsPayload = {
  toolCalls: [
    {
      name: 'list_or_get_resources',
      id: 'tc-args-1',
      args: { namespaces: 'bookinfo', resourceType: 'service' }
    }
  ],
  toolResults: [
    {
      id: 'tc-args-1',
      content: '{"services":["productpage","reviews","ratings","details"]}',
      status: 'success'
    }
  ],
  answer: 'Here are the services running in the bookinfo namespace.'
};

/** Minimal SSE stream with a single `error` event instead of a successful `end`. */
export function createMockStreamResponseWithError(errorMessage: string): string {
  let stream = '';
  stream += `data: ${JSON.stringify({ event: 'start', data: { conversation_id: 'mock-error-id' } })}\n\n`;
  stream += `data: ${JSON.stringify({ event: 'error', data: errorMessage })}\n\n`;
  return stream;
}

/** Resource name used by YAML create/patch/delete scenarios. */
export const AI_CHATBOT_TEST_VS = 'vs-ai-pw';

export const SECOND_PROVIDER_NAME = 'second-test-provider';

export type MockTroubleshootingProblem = {
  category: string;
  checks?: Array<{
    code: string;
    message: string;
    path?: string;
    severity?: string;
    suggestedPrompt?: string;
  }>;
  cluster?: string;
  id: string;
  impact: string;
  istioObject?: {
    group?: string;
    kind: string;
    name: string;
    namespace?: string;
    version?: string;
  };
  namespace?: string;
  problem: string;
  resource?: {
    group?: string;
    kind: string;
    name: string;
    namespace?: string;
    type: string;
    version?: string;
  };
  ruleId?: string;
  severity: 'critical' | 'warning';
  suggestedActions?: Array<{
    description: string;
    prompt: string;
    type: string;
  }>;
  suggestedPrompt?: string;
  target: string;
  title: string;
};

export const mockTroubleshootingProblems: MockTroubleshootingProblem[] = [
  {
    category: 'data_plane',
    id: 'sp-001',
    impact: 'Requests to productpage are failing',
    namespace: 'bookinfo',
    problem: 'Service productpage is returning 5xx errors.',
    resource: {
      kind: 'Service',
      name: 'productpage',
      namespace: 'bookinfo',
      type: 'service'
    },
    ruleId: 'dp-resource-unhealthy',
    severity: 'critical',
    suggestedActions: [
      {
        description: 'Analyze productpage errors',
        prompt: 'Why is productpage returning 5xx errors?',
        type: 'Analyze'
      }
    ],
    suggestedPrompt: 'Why is productpage failing?',
    target: 'Service: bookinfo/productpage',
    title: 'High HTTP 5xx error rate'
  },
  {
    category: 'data_plane',
    id: 'sp-wl-001',
    impact:
      'Workload (ReplicaSet) "kiali-traffic-generator" in namespace "bookinfo" is running without an Istio sidecar.',
    namespace: 'bookinfo',
    problem: 'missing Istio sidecar in injection-enabled namespace',
    resource: {
      kind: 'ReplicaSet',
      name: 'kiali-traffic-generator',
      namespace: 'bookinfo',
      type: 'workload'
    },
    ruleId: 'mesh-missing-sidecar',
    severity: 'warning',
    suggestedPrompt: 'Why is the sidecar missing?',
    target: 'Workload (ReplicaSet): bookinfo/kiali-traffic-generator',
    title: 'Workload kiali-traffic-generator is misconfigured'
  },
  {
    category: 'observability_stack',
    id: 'sp-prom-001',
    impact: 'Metrics are unavailable',
    problem: 'Prometheus endpoint is unreachable',
    resource: {
      kind: 'ObservabilityComponent',
      name: 'Prometheus',
      type: 'observability'
    },
    ruleId: 'obs-unreachable',
    severity: 'critical',
    suggestedPrompt: 'Why is Prometheus unreachable?',
    target: 'Prometheus',
    title: 'Prometheus is down'
  },
  {
    category: 'istio_objects',
    checks: [
      {
        code: 'KIA1107',
        message: 'Subset not found',
        path: 'spec/http[0]/route[1]/destination',
        severity: 'warning',
        suggestedPrompt: 'Why is route 1 missing a subset?'
      }
    ],
    id: 'sp-vs-001',
    impact: 'VirtualService "reviews" in namespace "bookinfo" fails validation.',
    istioObject: {
      group: 'networking.istio.io',
      kind: 'VirtualService',
      name: 'reviews',
      namespace: 'bookinfo',
      version: 'v1'
    },
    namespace: 'bookinfo',
    problem: 'VirtualService "reviews" fails validation',
    resource: {
      group: 'networking.istio.io',
      kind: 'VirtualService',
      name: 'reviews',
      namespace: 'bookinfo',
      type: 'istio',
      version: 'v1'
    },
    ruleId: 'istio-validation-warning',
    severity: 'warning',
    suggestedActions: [
      {
        description: 'Analyze VirtualService reviews',
        prompt: 'Analyze the YAML of VirtualService reviews',
        type: 'Analyze'
      }
    ],
    suggestedPrompt: 'Why does VirtualService reviews fail validation?',
    target: 'VirtualService: bookinfo/reviews',
    title: 'VirtualService reviews is invalid'
  }
];

function isoDaysAgo(days: number): string {
  return new Date(Date.now() - days * 24 * 60 * 60 * 1000).toISOString();
}

export function createMockUserUsageResponse(requestKind = 'all'): Record<string, unknown> {
  const factor = requestKind === 'troubleshooting' ? 0.4 : requestKind === 'chat' ? 0.6 : 1;
  const nowIso = isoDaysAgo(0);
  const week1 = isoDaysAgo(14);
  const week2 = isoDaysAgo(7);

  return {
    budget: {
      has_budget: true,
      interval: 'weekly',
      max_cost: 20,
      max_tokens: 2,
      remaining_cost: 12.5,
      remaining_tokens: 1.35
    },
    currentPeriod: {
      summary: {
        byModel: [
          {
            completionTokens: 0.1 * factor,
            cost: { currency: 'USD', input: 1.5 * factor, output: 1.0 * factor, total: 2.5 * factor },
            model: 'gpt-4o',
            promptTokens: 0.2 * factor,
            provider: 'openai',
            totalTokens: 0.3 * factor
          }
        ],
        byProvider: [
          {
            completionTokens: 0.1 * factor,
            cost: { currency: 'USD', input: 1.5 * factor, output: 1.0 * factor, total: 2.5 * factor },
            promptTokens: 0.2 * factor,
            provider: 'openai',
            totalTokens: 0.3 * factor
          },
          {
            completionTokens: 0.1 * factor,
            cost: { currency: 'USD', input: 1.5 * factor, output: 1.0 * factor, total: 2.5 * factor },
            promptTokens: 0.2 * factor,
            provider: 'total',
            totalTokens: 0.3 * factor
          }
        ]
      },
      timeSeries: {
        series: [
          {
            model: 'gpt-4o',
            points: [
              {
                completionTokens: 0.1 * factor,
                cost: { currency: 'USD', input: 1.5 * factor, output: 1.0 * factor, total: 2.5 * factor },
                promptTokens: 0.2 * factor,
                timestamp: nowIso,
                totalTokens: 0.3 * factor
              }
            ],
            provider: 'openai'
          }
        ],
        step: '3600',
        window: 'weekly'
      },
      tokenUnit: 'millions'
    },
    metrics: {
      summary: {
        byModel: [
          {
            completionTokens: 0.25 * factor,
            cost: { currency: 'USD', input: 4.5 * factor, output: 3.0 * factor, total: 7.5 * factor },
            model: 'gpt-4o',
            promptTokens: 0.4 * factor,
            provider: 'openai',
            totalTokens: 0.65 * factor
          }
        ],
        byProvider: [
          {
            completionTokens: 0.25 * factor,
            cost: { currency: 'USD', input: 4.5 * factor, output: 3.0 * factor, total: 7.5 * factor },
            promptTokens: 0.4 * factor,
            provider: 'openai',
            totalTokens: 0.65 * factor
          },
          {
            completionTokens: 0.25 * factor,
            cost: { currency: 'USD', input: 4.5 * factor, output: 3.0 * factor, total: 7.5 * factor },
            promptTokens: 0.4 * factor,
            provider: 'total',
            totalTokens: 0.65 * factor
          }
        ]
      },
      timeSeries: {
        series: [
          {
            model: 'gpt-4o',
            points: [
              {
                completionTokens: 0.1 * factor,
                cost: { currency: 'USD', input: 2.0 * factor, output: 1.5 * factor, total: 3.5 * factor },
                promptTokens: 0.15 * factor,
                timestamp: week1,
                totalTokens: 0.25 * factor
              },
              {
                completionTokens: 0.15 * factor,
                cost: { currency: 'USD', input: 2.5 * factor, output: 1.5 * factor, total: 4.0 * factor },
                promptTokens: 0.25 * factor,
                timestamp: week2,
                totalTokens: 0.4 * factor
              }
            ],
            provider: 'openai'
          }
        ],
        step: 'weekly',
        window: 'weekly'
      },
      tokenUnit: 'millions'
    },
    session:
      requestKind === 'troubleshooting'
        ? [
            {
              completion_tokens: 12000,
              last_updated: nowIso,
              model: 'gpt-4o',
              prompt_tokens: 28000,
              provider: 'openai',
              request: 'troubleshooting',
              request_count: 2,
              since: week2,
              total_tokens: 40000,
              user_id: 'anonymous'
            }
          ]
        : [
            {
              completion_tokens: 30000,
              last_updated: nowIso,
              model: 'gpt-4o',
              prompt_tokens: 70000,
              provider: 'openai',
              request: 'chat',
              request_count: 4,
              since: week2,
              total_tokens: 100000,
              user_id: 'anonymous'
            }
          ]
  };
}

export function createMockClusterUsageResponse(
  options: {
    limit?: number;
    requestKind?: string;
    window?: string;
  } = {}
): Record<string, unknown> {
  const { limit = 5, requestKind = 'all', window = 'weekly' } = options;
  const factor = requestKind === 'troubleshooting' ? 0.5 : requestKind === 'chat' ? 0.75 : 1;
  const point1 = isoDaysAgo(14);
  const point2 = isoDaysAgo(7);

  return {
    summary: {
      byModel: [
        {
          completionTokens: 0.3 * factor,
          cost: { currency: 'USD', input: 5.0 * factor, output: 3.0 * factor, total: 8.0 * factor },
          model: 'gpt-4o',
          promptTokens: 0.5 * factor,
          provider: 'openai',
          totalTokens: 0.8 * factor
        },
        {
          completionTokens: 0.15 * factor,
          cost: { currency: 'USD', input: 1.5 * factor, output: 1.0 * factor, total: 2.5 * factor },
          model: 'gemini-2.5-flash',
          promptTokens: 0.25 * factor,
          provider: 'google',
          totalTokens: 0.4 * factor
        }
      ],
      byProvider: [
        {
          completionTokens: 0.3 * factor,
          cost: { currency: 'USD', input: 5.0 * factor, output: 3.0 * factor, total: 8.0 * factor },
          promptTokens: 0.5 * factor,
          provider: 'openai',
          totalTokens: 0.8 * factor
        },
        {
          completionTokens: 0.15 * factor,
          cost: { currency: 'USD', input: 1.5 * factor, output: 1.0 * factor, total: 2.5 * factor },
          promptTokens: 0.25 * factor,
          provider: 'google',
          totalTokens: 0.4 * factor
        },
        {
          completionTokens: 0.45 * factor,
          cost: { currency: 'USD', input: 6.5 * factor, output: 4.0 * factor, total: 10.5 * factor },
          promptTokens: 0.75 * factor,
          provider: 'total',
          totalTokens: 1.2 * factor
        }
      ]
    },
    timeSeries: {
      series: [
        {
          model: 'gpt-4o',
          points: [
            {
              completionTokens: 0.12 * factor,
              cost: { currency: 'USD', input: 2.0 * factor, output: 1.2 * factor, total: 3.2 * factor },
              promptTokens: 0.2 * factor,
              timestamp: point1,
              totalTokens: 0.32 * factor
            },
            {
              completionTokens: 0.18 * factor,
              cost: { currency: 'USD', input: 3.0 * factor, output: 1.8 * factor, total: 4.8 * factor },
              promptTokens: 0.3 * factor,
              timestamp: point2,
              totalTokens: 0.48 * factor
            }
          ],
          provider: 'openai'
        },
        {
          model: 'gemini-2.5-flash',
          points: [
            {
              completionTokens: 0.06 * factor,
              cost: { currency: 'USD', input: 0.6 * factor, output: 0.4 * factor, total: 1.0 * factor },
              promptTokens: 0.1 * factor,
              timestamp: point1,
              totalTokens: 0.16 * factor
            },
            {
              completionTokens: 0.09 * factor,
              cost: { currency: 'USD', input: 0.9 * factor, output: 0.6 * factor, total: 1.5 * factor },
              promptTokens: 0.15 * factor,
              timestamp: point2,
              totalTokens: 0.24 * factor
            }
          ],
          provider: 'google'
        }
      ],
      step: window,
      window
    },
    tokenUnit: 'millions',
    topSummary: {
      topModels: [
        {
          cost: { currency: 'USD', input: 5.0 * factor, output: 3.0 * factor, total: 8.0 * factor },
          model: 'gpt-4o',
          provider: 'openai',
          totalTokens: 0.8 * factor
        },
        {
          cost: { currency: 'USD', input: 1.5 * factor, output: 1.0 * factor, total: 2.5 * factor },
          model: 'gemini-2.5-flash',
          provider: 'google',
          totalTokens: 0.4 * factor
        }
      ].slice(0, limit),
      topUsers: [
        {
          cost: { currency: 'USD', input: 4.2 * factor, output: 2.8 * factor, total: 7.0 * factor },
          totalTokens: 0.75 * factor,
          username: 'alice'
        },
        {
          cost: { currency: 'USD', input: 2.3 * factor, output: 1.2 * factor, total: 3.5 * factor },
          totalTokens: 0.45 * factor,
          username: 'bob'
        }
      ].slice(0, limit)
    }
  };
}
