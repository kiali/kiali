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
    cluster: 'east',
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
    cluster: 'west',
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
    cluster: 'east',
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
  namespaces: {
    activeNamespaces: Array<{ cluster?: string; name: string }>;
    items?: Array<{ cluster?: string; name: string }>;
  };
  userSettings: { duration: number; refreshInterval: number };
};

const testState = (hideRules: TroubleshootingHideRules = emptyTroubleshootingHideRules()): TestState => ({
  ai: {
    chat: { allowed: true, enabled: true },
    enabled: true,
    troubleshooting: { ...INITIAL_TROUBLESHOOTING_STATE, hideRules }
  },
  globalState: { kiosk: '', language: 'en' },
  namespaces: {
    activeNamespaces: [{ cluster: 'east', name: 'bookinfo' }],
    items: [
      { cluster: 'east', name: 'bookinfo' },
      { cluster: 'west', name: 'istio-system' }
    ]
  },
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

  it('shows only title and info icon in Problem column and opens details popover on click', async () => {
    (API.getAITroubleshooting as Mock).mockResolvedValue({ data: sampleProblems });

    renderListPage();

    expect(await screen.findByText('Service "productpage" is UNHEALTHY')).toBeInTheDocument();
    const table = document.querySelector('table')!;
    expect(within(table).queryByText('High HTTP 5xx error rate')).not.toBeInTheDocument();
    expect(within(table).queryByText('Details')).not.toBeInTheDocument();

    const infoButtons = within(table).getAllByTestId('troubleshooting-list-details');
    expect(infoButtons).toHaveLength(3);

    // Click info icon on productpage row (index 1: Prometheus, productpage, ratings)
    fireEvent.click(infoButtons[1]);
    expect(await screen.findByText('High HTTP 5xx error rate')).toBeInTheDocument();
    expect(screen.getByText('Requests to productpage are failing')).toBeInTheDocument();
  });

  it('hides by namespace with autocompletion and by resource/component via the inline Hide selector', async () => {
    (API.getAITroubleshooting as Mock).mockResolvedValue({ data: sampleProblems });

    renderListPage();

    expect(await screen.findByText('Service "productpage" is UNHEALTHY')).toBeInTheDocument();
    expect(screen.queryByTestId('troubleshooting-manage-hidden')).not.toBeInTheDocument();

    // Open namespace autocomplete input and filter for "book"
    const nsInput = screen.getByTestId('troubleshooting-hide-namespace-input');
    await userEvent.click(nsInput);
    expect(await screen.findByRole('option', { name: 'istio-system' })).toBeInTheDocument();
    await userEvent.type(nsInput, 'book');
    expect(screen.queryByRole('option', { name: 'istio-system' })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('option', { name: 'bookinfo' }));

    // Switch Hide selector to Resource / Component and hide Observability
    await userEvent.click(screen.getByTestId('troubleshooting-hide-kind-toggle'));
    await userEvent.click(await screen.findByRole('option', { name: 'Resource / Component' }));
    await userEvent.click(screen.getByTestId('troubleshooting-hide-type-toggle'));
    await userEvent.click(await screen.findByRole('option', { name: 'Observability' }));

    await waitFor(() => {
      const table = document.querySelector('table')!;
      expect(within(table).queryByText('Service "productpage" is UNHEALTHY')).not.toBeInTheDocument();
      expect(within(table).queryByText('Prometheus is UNREACHABLE')).not.toBeInTheDocument();
    });
    expect(screen.getByText('Service "ratings" is DEGRADED')).toBeInTheDocument();

    // Hidden filters bar lives inside the toolbar with title "Hidden filters:", badges, and Clear all filters
    const toolbar = document.getElementById('filter-selection')!;
    const activeBar = within(toolbar).getByTestId('troubleshooting-active-hide-rules');
    expect(activeBar).toHaveTextContent('Hidden filters:');
    expect(activeBar).toHaveTextContent('bookinfo');
    expect(activeBar).toHaveTextContent('Observability');
    expect(within(toolbar).getByRole('button', { name: 'Clear all filters' })).toBeInTheDocument();

    // Unhide namespace bookinfo via chip close button
    fireEvent.click(within(activeBar).getByLabelText('Unhide namespace {{ns}} {"ns":"bookinfo"}'));
    expect(await screen.findByText('Service "productpage" is UNHEALTHY')).toBeInTheDocument();
  });

  it('separates regular and Hidden filters with a divider and clears both via Clear all filters', async () => {
    (API.getAITroubleshooting as Mock).mockResolvedValue({ data: sampleProblems });

    const { store } = renderListPage(
      {
        ...emptyTroubleshootingHideRules(),
        namespaces: ['bookinfo']
      },
      '/troubleshooting?severity=warning'
    );

    expect(await screen.findByText('Service "ratings" is DEGRADED')).toBeInTheDocument();

    const toolbar = document.getElementById('filter-selection')!;
    const hiddenFilters = within(toolbar).getByTestId('troubleshooting-active-hide-rules');
    const clearAllFilters = within(toolbar).getByRole('button', { name: 'Clear all filters' });
    expect(toolbar.querySelector('.pf-v6-c-divider')).toBeInTheDocument();
    expect(hiddenFilters.compareDocumentPosition(clearAllFilters) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();

    fireEvent.click(clearAllFilters);
    await waitFor(() => {
      expect(screen.queryByTestId('troubleshooting-active-hide-rules')).not.toBeInTheDocument();
    });
    expect(within(toolbar).queryByText('Warning')).not.toBeInTheDocument();
    expect(store.getState().ai.troubleshooting.hideRules).toEqual(emptyTroubleshootingHideRules());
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

  it('renders Cluster column between Category and Namespace, filters by Cluster, and hides by Cluster', async () => {
    (API.getAITroubleshooting as Mock).mockResolvedValue({ data: sampleProblems });

    renderListPage();

    expect(await screen.findByText('Service "productpage" is UNHEALTHY')).toBeInTheDocument();

    const table = document.querySelector('table')!;
    const headers = within(table)
      .getAllByRole('columnheader')
      .map(th => th.textContent?.trim());
    const categoryIdx = headers.indexOf('Category');
    const clusterIdx = headers.indexOf('Cluster');
    const namespaceIdx = headers.indexOf('Namespace');
    expect(categoryIdx).toBeGreaterThanOrEqual(0);
    expect(clusterIdx).toBe(categoryIdx + 1);
    expect(namespaceIdx).toBe(clusterIdx + 1);

    // Filter by Cluster
    await userEvent.click(document.getElementById('filter_select_type-toggle')!);
    await userEvent.click(await screen.findByRole('option', { name: 'Cluster' }));
    const filterInput = screen.getByPlaceholderText('Filter by Cluster');
    await userEvent.type(filterInput, 'west{enter}');

    await waitFor(() => {
      expect(within(table).getByText('Service "ratings" is DEGRADED')).toBeInTheDocument();
      expect(within(table).queryByText('Service "productpage" is UNHEALTHY')).not.toBeInTheDocument();
      expect(within(table).queryByText('Prometheus is UNREACHABLE')).not.toBeInTheDocument();
    });

    // Clear filter and test Hide by Cluster with autocompletion
    await userEvent.click(screen.getByRole('button', { name: 'Clear all filters' }));
    expect(await within(table).findByText('Service "productpage" is UNHEALTHY')).toBeInTheDocument();

    await userEvent.click(screen.getByTestId('troubleshooting-hide-kind-toggle'));
    await userEvent.click(await screen.findByRole('option', { name: 'Cluster' }));

    const clusterInput = screen.getByTestId('troubleshooting-hide-cluster-input');
    await userEvent.click(clusterInput);
    expect(await screen.findByRole('option', { name: 'east' })).toBeInTheDocument();
    expect(screen.getByRole('option', { name: 'west' })).toBeInTheDocument();
    await userEvent.click(screen.getByRole('option', { name: 'east' }));

    await waitFor(() => {
      expect(within(table).getByText('Service "ratings" is DEGRADED')).toBeInTheDocument();
      expect(within(table).queryByText('Service "productpage" is UNHEALTHY')).not.toBeInTheDocument();
      expect(within(table).queryByText('Prometheus is UNREACHABLE')).not.toBeInTheDocument();
    });

    const activeBar = screen.getByTestId('troubleshooting-active-hide-rules');
    expect(activeBar).toHaveTextContent('east');
    fireEvent.click(within(activeBar).getByLabelText('Unhide cluster {{cluster}} {"cluster":"east"}'));
    expect(await within(table).findByText('Service "productpage" is UNHEALTHY')).toBeInTheDocument();
  });

  it('keeps Istio Gateway and Kubernetes Gateway with same namespace and name in separate rows and hides independently', async () => {
    const gatewayProblems: TroubleshootingProblem[] = [
      {
        category: 'istio_objects',
        cluster: 'east',
        id: 'istio-bookinfo-gateway.networking.k8s.io-gateway-shared-gw',
        impact: 'K8s Gateway fails validation',
        istioObject: {
          group: 'gateway.networking.k8s.io',
          kind: 'Gateway',
          name: 'shared-gw',
          namespace: 'bookinfo',
          version: 'v1'
        },
        namespace: 'bookinfo',
        problem: 'Gateway "shared-gw" fails validation',
        resource: {
          group: 'gateway.networking.k8s.io',
          kind: 'Gateway',
          name: 'shared-gw',
          namespace: 'bookinfo',
          type: 'istio',
          version: 'v1'
        },
        ruleId: 'istio-validation-failed',
        severity: 'critical',
        target: 'Gateway: bookinfo/shared-gw',
        title: 'K8s Gateway validation failed'
      },
      {
        category: 'istio_objects',
        cluster: 'east',
        id: 'istio-bookinfo-networking.istio.io-gateway-shared-gw',
        impact: 'Istio Gateway fails validation',
        istioObject: {
          group: 'networking.istio.io',
          kind: 'Gateway',
          name: 'shared-gw',
          namespace: 'bookinfo',
          version: 'v1'
        },
        namespace: 'bookinfo',
        problem: 'Gateway "shared-gw" fails validation',
        resource: {
          group: 'networking.istio.io',
          kind: 'Gateway',
          name: 'shared-gw',
          namespace: 'bookinfo',
          type: 'istio',
          version: 'v1'
        },
        ruleId: 'istio-validation-failed',
        severity: 'critical',
        target: 'Gateway: bookinfo/shared-gw',
        title: 'Istio Gateway validation failed'
      }
    ];
    (API.getAITroubleshooting as Mock).mockResolvedValue({ data: gatewayProblems });

    renderListPage();

    expect(await screen.findByText('K8s Gateway validation failed')).toBeInTheDocument();
    expect(screen.getByText('Istio Gateway validation failed')).toBeInTheDocument();

    const kebabs = screen.getAllByLabelText('Kebab toggle');
    expect(kebabs).toHaveLength(2);
    fireEvent.click(kebabs[1]);
    fireEvent.click(await screen.findByText('Hide this problem'));

    await waitFor(() => {
      const table = document.querySelector('table')!;
      expect(within(table).queryByText('K8s Gateway validation failed')).not.toBeInTheDocument();
      expect(within(table).getByText('Istio Gateway validation failed')).toBeInTheDocument();
    });
  });

  it('crops hidden problem chips and shows tooltip with id and cluster/namespace/resource', async () => {
    (API.getAITroubleshooting as Mock).mockResolvedValue({ data: sampleProblems });

    renderListPage({
      ...emptyTroubleshootingHideRules(),
      problemIds: ['dp-default-bookinfo-service-productpage']
    });

    expect(await screen.findByText('Service "ratings" is DEGRADED')).toBeInTheDocument();
    const activeBar = screen.getByTestId('troubleshooting-active-hide-rules');
    const chipText = within(activeBar).getByText('Service "productpage" is UNHEALTHY');
    expect(chipText.tagName).toBe('SPAN');
    expect(getComputedStyle(chipText).textOverflow).toBe('ellipsis');

    await userEvent.hover(chipText);
    expect(await screen.findByText('east/bookinfo/productpage')).toBeInTheDocument();
    expect(screen.getByText('ID: {{id}} {"id":"dp-default-bookinfo-service-productpage"}')).toBeInTheDocument();
  });
});
