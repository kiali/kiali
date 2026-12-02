import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { Mock } from '@rstest/core';
import { Provider } from 'react-redux';
import { MemoryRouter } from 'react-router';
import { createStore, type Store } from 'redux';

import type { KialiAppAction } from 'actions/KialiAppAction';
import { triggerRefresh } from 'hooks/refresh';
import { AiTroubleshootingStateReducer, INITIAL_TROUBLESHOOTING_STATE } from 'reducers/ChatAIState';
import * as API from 'services/Api';
import type { TroubleshootingAIState } from 'store/Store';
import type { TroubleshootingHideRules, TroubleshootingProblem } from 'types/Chatbot';
import { emptyTroubleshootingHideRules, readTroubleshootingHideRules } from 'utils/TroubleshootingStorage';
import { TroubleshootingListPage } from '../TroubleshootingListPage';

rstest.mock('services/Api', () => ({
  getAITroubleshooting: rstest.fn(),
  getErrorString: rstest.fn(() => 'Unable to load')
}));

const sampleProblems: TroubleshootingProblem[] = [
  {
    category: 'data_plane',
    id: 'dp-default-bookinfo-service-productpage',
    impact: 'Requests to productpage are failing',
    namespace: 'bookinfo',
    problem: 'High HTTP 5xx error rate',
    resource: { kind: 'Service', name: 'productpage', namespace: 'bookinfo', type: 'service' },
    ruleId: 'dp-resource-unhealthy',
    severity: 'critical',
    suggestedActions: [{ description: 'Analyze productpage', prompt: 'Why is productpage failing?', type: 'Analyze' }],
    suggestedPrompt: 'Why is productpage failing?',
    target: 'Service: bookinfo/productpage',
    title: 'Service "productpage" is UNHEALTHY'
  },
  {
    category: 'data_plane',
    id: 'dp-default-alpha-service-ratings',
    impact: 'Ratings service is degraded',
    namespace: 'alpha',
    problem: 'health is DEGRADED',
    resource: { kind: 'Service', name: 'ratings', namespace: 'alpha', type: 'service' },
    ruleId: 'dp-resource-unhealthy',
    severity: 'warning',
    suggestedPrompt: 'Why is ratings degraded?',
    target: 'Service: alpha/ratings',
    title: 'Service "ratings" is DEGRADED'
  },
  {
    category: 'observability_stack',
    id: 'obs-prometheus',
    impact: 'Metrics are unavailable',
    problem: 'status is UNREACHABLE',
    resource: { kind: 'ObservabilityComponent', name: 'Prometheus', type: 'observability' },
    ruleId: 'obs-unreachable',
    severity: 'critical',
    suggestedPrompt: 'Why is Prometheus unreachable?',
    target: 'Prometheus',
    title: 'Prometheus is UNREACHABLE'
  }
];

type TestState = {
  ai: {
    chat: { allowed: boolean; enabled: boolean };
    enabled: boolean;
    troubleshooting: TroubleshootingAIState;
  };
  globalState: { kiosk: string; language: string };
  namespaces: { activeNamespaces: Array<{ name: string }> };
  userSettings: { duration: number; refreshInterval: number };
};

const testState = (hideRules: TroubleshootingHideRules = emptyTroubleshootingHideRules()): TestState => ({
  ai: {
    chat: { allowed: true, enabled: true },
    enabled: true,
    troubleshooting: { ...INITIAL_TROUBLESHOOTING_STATE, hideRules }
  },
  globalState: { kiosk: '', language: 'en' },
  namespaces: { activeNamespaces: [{ name: 'bookinfo' }] },
  userSettings: { duration: 600, refreshInterval: 0 }
});

const testReducer = (state: TestState = testState(), action: KialiAppAction): TestState => ({
  ...state,
  ai: {
    ...state.ai,
    troubleshooting: AiTroubleshootingStateReducer(state.ai.troubleshooting, action)
  }
});

const renderListPage = (
  hideRules: TroubleshootingHideRules = emptyTroubleshootingHideRules(),
  initialEntry = '/troubleshooting'
): ReturnType<typeof render> & { store: Store<TestState, KialiAppAction> } => {
  const store = createStore(testReducer, testState(hideRules));
  return {
    store,
    ...render(
      <Provider store={store}>
        <MemoryRouter initialEntries={[initialEntry]}>
          <TroubleshootingListPage />
        </MemoryRouter>
      </Provider>
    )
  };
};

describe('TroubleshootingListPage', () => {
  beforeEach(() => {
    rstest.clearAllMocks();
    sessionStorage.clear();
  });

  it('loads flat problems and fetches again when refresh is triggered', async () => {
    (API.getAITroubleshooting as Mock).mockResolvedValue({ data: sampleProblems });

    renderListPage();

    expect(await screen.findByText('Service "productpage" is UNHEALTHY')).toBeInTheDocument();
    expect(screen.getByText('Service "ratings" is DEGRADED')).toBeInTheDocument();
    expect(screen.getByText('Prometheus is UNREACHABLE')).toBeInTheDocument();
    expect(API.getAITroubleshooting).toHaveBeenCalledTimes(1);

    await act(async () => {
      triggerRefresh();
    });

    await waitFor(() => {
      expect(API.getAITroubleshooting).toHaveBeenCalledTimes(2);
    });
  });

  it('hides individual problem, similar rule, namespace, and resource type via row actions and persists rules', async () => {
    (API.getAITroubleshooting as Mock).mockResolvedValue({ data: sampleProblems });

    renderListPage();

    expect(await screen.findByText('Service "productpage" is UNHEALTHY')).toBeInTheDocument();

    // Open kebab on first visible row (Prometheus or productpage depending on title tie-break: Prometheus comes before Service)
    const kebabs = screen.getAllByLabelText('Kebab toggle');
    fireEvent.click(kebabs[0]);

    // Click "Hide this problem"
    fireEvent.click(await screen.findByText('Hide this problem'));

    await waitFor(() => {
      const table = document.querySelector('table')!;
      expect(within(table).queryByText('Prometheus is UNREACHABLE')).not.toBeInTheDocument();
    });
    expect(screen.getByTestId('troubleshooting-active-hide-rules')).toHaveTextContent('Prometheus is UNREACHABLE');
    expect(screen.getByTestId('troubleshooting-list-show-ignored')).toBeInTheDocument();

    // Hide similar problems on productpage (ruleId: dp-resource-unhealthy hides both productpage and ratings)
    const nextKebabs = screen.getAllByLabelText('Kebab toggle');
    fireEvent.click(nextKebabs[0]);
    fireEvent.click(await screen.findByText(/Hide similar problems/));

    await waitFor(() => {
      expect(screen.getByText('All problems are currently hidden')).toBeInTheDocument();
    });

    expect(readTroubleshootingHideRules().problemIds).toEqual(['obs-prometheus']);
    expect(readTroubleshootingHideRules().ruleIds).toEqual(['dp-resource-unhealthy']);

    // Clear all via empty state button
    fireEvent.click(screen.getByTestId('troubleshooting-empty-clear-rules'));
    expect(await screen.findByText('Service "productpage" is UNHEALTHY')).toBeInTheDocument();
    expect(screen.getByText('Service "ratings" is DEGRADED')).toBeInTheDocument();
    expect(screen.getByText('Prometheus is UNREACHABLE')).toBeInTheDocument();
  });

  it('hides by namespace and resource type via the Hide rules modal', async () => {
    (API.getAITroubleshooting as Mock).mockResolvedValue({ data: sampleProblems });

    renderListPage();

    expect(await screen.findByText('Service "productpage" is UNHEALTHY')).toBeInTheDocument();

    fireEvent.click(screen.getByTestId('troubleshooting-manage-hidden'));
    const nsInput = await screen.findByTestId('troubleshooting-hide-namespace-input');
    fireEvent.change(nsInput, { target: { value: 'bookinfo' } });
    fireEvent.click(screen.getByTestId('troubleshooting-hide-namespace-submit'));

    // Also hide observability resource type
    await userEvent.selectOptions(screen.getByTestId('troubleshooting-hide-type-select'), 'observability');
    fireEvent.click(screen.getByTestId('troubleshooting-hide-type-submit'));

    fireEvent.click(screen.getByTestId('troubleshooting-hide-rules-close'));

    await waitFor(() => {
      const table = document.querySelector('table')!;
      expect(within(table).queryByText('Service "productpage" is UNHEALTHY')).not.toBeInTheDocument();
      expect(within(table).queryByText('Prometheus is UNREACHABLE')).not.toBeInTheDocument();
    });
    expect(screen.getByText('Service "ratings" is DEGRADED')).toBeInTheDocument();

    // Active hide rules bar shows hidden namespace and resource type
    const activeBar = screen.getByTestId('troubleshooting-active-hide-rules');
    expect(activeBar).toHaveTextContent('bookinfo');
    expect(activeBar).toHaveTextContent('Observability');

    // Unhide namespace bookinfo via chip close button
    fireEvent.click(within(activeBar).getByLabelText('Unhide namespace {{ns}} {"ns":"bookinfo"}'));
    expect(await screen.findByText('Service "productpage" is UNHEALTHY')).toBeInTheDocument();
  });

  it('collapses quick-pick chips in the Hide rules modal after 4 items with an overflow toggle', async () => {
    const manyNsProblems: TroubleshootingProblem[] = ['ns-1', 'ns-2', 'ns-3', 'ns-4', 'ns-5', 'ns-6'].map(ns => ({
      category: 'data_plane',
      id: `dp-${ns}`,
      impact: `${ns} unhealthy`,
      namespace: ns,
      problem: 'health is DEGRADED',
      resource: { kind: 'Service', name: 'svc', namespace: ns, type: 'service' },
      ruleId: 'dp-resource-unhealthy',
      severity: 'warning',
      target: `Service: ${ns}/svc`,
      title: `Service "${ns}/svc" is DEGRADED`
    }));
    (API.getAITroubleshooting as Mock).mockResolvedValue({ data: manyNsProblems });

    renderListPage();

    expect(await screen.findByText('Service "ns-1/svc" is DEGRADED')).toBeInTheDocument();
    fireEvent.click(screen.getByTestId('troubleshooting-manage-hidden'));

    const modal = await screen.findByTestId('troubleshooting-hide-rules-modal');
    expect(within(modal).getByTestId('troubleshooting-quick-hide-ns-ns-1')).toBeInTheDocument();
    expect(within(modal).getByTestId('troubleshooting-quick-hide-ns-ns-4')).toBeInTheDocument();
    expect(within(modal).queryByTestId('troubleshooting-quick-hide-ns-ns-5')).not.toBeInTheDocument();

    fireEvent.click(within(modal).getByText('2 more'));
    expect(within(modal).getByTestId('troubleshooting-quick-hide-ns-ns-5')).toBeInTheDocument();
    expect(within(modal).getByTestId('troubleshooting-quick-hide-ns-ns-6')).toBeInTheDocument();
  });

  it('shows hidden problems when showIgnored=true in URL and allows unhiding', async () => {
    (API.getAITroubleshooting as Mock).mockResolvedValue({ data: sampleProblems });

    renderListPage(
      {
        ...emptyTroubleshootingHideRules(),
        namespaces: ['bookinfo']
      },
      '/troubleshooting?showIgnored=true'
    );

    expect(await screen.findByText('Service "productpage" is UNHEALTHY')).toBeInTheDocument();
    expect(screen.queryByText('Service "ratings" is DEGRADED')).not.toBeInTheDocument();

    fireEvent.click(screen.getByLabelText('Kebab toggle'));
    fireEvent.click(await screen.findByText(/Unhide namespace/));

    await waitFor(() => {
      expect(screen.getByText('No hidden problems')).toBeInTheDocument();
    });
  });
});
