import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { Mock } from '@rstest/core';
import { Provider } from 'react-redux';
import { Link, MemoryRouter } from 'react-router';
import { RouterProvider } from 'react-router/dom';
import { createStore, type Store } from 'redux';

import type { KialiAppAction } from 'actions/KialiAppAction';
import { navigateApp, router, setRouter, URLParam } from 'app/History';
import { FilterSelected } from 'components/Filters/StatefulFilters';
import { Paths } from 'config/Paths';
import { serverConfig, setServerConfig } from 'config/ServerConfig';
import { triggerRefresh } from 'hooks/refresh';
import { i18n } from 'i18n';
import { AiTroubleshootingStateReducer, INITIAL_TROUBLESHOOTING_STATE } from 'reducers/ChatAIState';
import { INITIAL_TROUBLESHOOTING_LIST_STATE, TroubleshootingListStateReducer } from 'reducers/TroubleshootingListState';
import * as API from 'services/Api';
import type { TroubleshootingAIState, TroubleshootingListState } from 'store/Store';
import type { TroubleshootingHideRules, TroubleshootingProblem } from 'types/Chatbot';
import { emptyTroubleshootingHideRules, readTroubleshootingHideRules } from 'utils/TroubleshootingStorage';
import { TroubleshootingListPage } from '../TroubleshootingListPage';

rstest.mock('services/Api', () => ({
  getAITroubleshooting: rstest.fn(),
  getErrorString: rstest.fn(() => 'Unable to load')
}));

const originalServerConfig = serverConfig;
const eastCluster = {
  accessible: true,
  apiEndpoint: '',
  isKialiHome: true,
  kialiInstances: [],
  name: 'east',
  secretName: ''
};
const westCluster = { ...eastCluster, isKialiHome: false, name: 'west' };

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
  troubleshootingList: TroubleshootingListState;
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
  troubleshootingList: INITIAL_TROUBLESHOOTING_LIST_STATE,
  userSettings: { duration: 600, refreshInterval: 0 }
});

const testReducer = (state: TestState = testState(), action: KialiAppAction): TestState => ({
  ...state,
  ai: {
    ...state.ai,
    troubleshooting: AiTroubleshootingStateReducer(state.ai.troubleshooting, action)
  },
  troubleshootingList: TroubleshootingListStateReducer(state.troubleshootingList, action)
});

const renderListPage = (
  hideRules: TroubleshootingHideRules = emptyTroubleshootingHideRules(),
  initialEntry = '/troubleshooting'
): ReturnType<typeof render> & { store: Store<TestState, KialiAppAction> } => {
  setRouter([{ path: '*', element: <></> }], '/');
  void navigateApp(initialEntry, { replace: true });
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
    FilterSelected.resetFilters(Paths.TROUBLESHOOTING);
    setRouter([{ path: '/', element: <></> }], '/');
  });

  afterEach(() => {
    setServerConfig(originalServerConfig);
    setRouter([{ path: '/', element: <></> }], '/');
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

  it('uses Text as the default filter and reads shared search URLs', async () => {
    (API.getAITroubleshooting as Mock).mockResolvedValue({ data: sampleProblems });

    renderListPage(undefined, '/troubleshooting?search=HTTP%205xx');

    expect(screen.getByRole('button', { name: 'Text' })).toBeInTheDocument();
    expect(screen.getByPlaceholderText('Filter by text substring')).toBeInTheDocument();
    expect(await screen.findByText('Service "productpage" is UNHEALTHY')).toBeInTheDocument();
    expect(screen.queryByText('Service "ratings" is DEGRADED')).not.toBeInTheDocument();
  });

  it('restores the last filters on menu navigation and honors URL filters and history', async () => {
    (API.getAITroubleshooting as Mock).mockResolvedValue({ data: sampleProblems });
    setRouter([
      { path: '/', element: <Link to="/troubleshooting">Troubleshooting</Link> },
      { path: '/troubleshooting', element: <TroubleshootingListPage /> }
    ]);

    try {
      await router.navigate('/');
      const store = createStore(testReducer, testState());
      render(
        <Provider store={store}>
          <RouterProvider router={router} />
        </Provider>
      );

      const openTroubleshooting = async (): Promise<void> => {
        await userEvent.click(screen.getByRole('link', { name: 'Troubleshooting' }));
      };
      const navigate = async (to: string | number): Promise<void> => {
        await act(async () => {
          await router.navigate(to);
        });
      };
      const productpage = 'Service "productpage" is UNHEALTHY';
      const ratings = 'Service "ratings" is DEGRADED';

      await openTroubleshooting();
      expect(await screen.findByText(ratings)).toBeInTheDocument();
      await userEvent.type(screen.getByPlaceholderText('Filter by text substring'), 'HTTP 5xx{enter}');
      expect(screen.queryByText(ratings)).not.toBeInTheDocument();

      await navigate(-1);
      expect(screen.getByText(ratings)).toBeInTheDocument();
      await navigate(1);
      expect(screen.queryByText(ratings)).not.toBeInTheDocument();

      await navigate('/');
      await openTroubleshooting();
      expect(await screen.findByText(productpage)).toBeInTheDocument();
      expect(screen.queryByText(ratings)).not.toBeInTheDocument();
      expect(new URLSearchParams(router.state.location.search).get('search')).toBe('HTTP 5xx');

      await navigate('/');
      await navigate('/troubleshooting?severity=warning');
      expect(await screen.findByText(ratings)).toBeInTheDocument();
      expect(screen.queryByText(productpage)).not.toBeInTheDocument();

      await userEvent.click(screen.getByRole('button', { name: 'Clear all filters' }));
      await navigate('/');
      await openTroubleshooting();
      expect(await screen.findByText(productpage)).toBeInTheDocument();
      expect(screen.getByText(ratings)).toBeInTheDocument();
    } finally {
      setRouter([{ path: '/', element: <></> }], '/');
    }
  });

  it('uses a stable ID for translated selections and accepts legacy label URLs', async () => {
    (API.getAITroubleshooting as Mock).mockResolvedValue({ data: sampleProblems });
    setRouter([
      { path: '/', element: <Link to="/troubleshooting">Troubleshooting</Link> },
      { path: '/troubleshooting', element: <TroubleshootingListPage /> }
    ]);
    let warningLabel = 'Avertissement';
    const originalTranslate = i18n.t;
    const translation = rstest
      .spyOn(i18n, 't')
      .mockImplementation((...args) =>
        args[0] === 'Warning' ? warningLabel : Reflect.apply(originalTranslate, i18n, args)
      );

    try {
      await router.navigate('/troubleshooting');
      render(
        <Provider store={createStore(testReducer, testState())}>
          <RouterProvider router={router} />
        </Provider>
      );

      const productpage = 'Service "productpage" is UNHEALTHY';
      const ratings = 'Service "ratings" is DEGRADED';
      expect(await screen.findByText(productpage)).toBeInTheDocument();

      await userEvent.click(screen.getByRole('button', { name: 'Text' }));
      await userEvent.click(await screen.findByRole('option', { name: 'Severity' }));
      await userEvent.click(screen.getByRole('button', { name: 'Filter by Severity' }));
      await userEvent.click(await screen.findByRole('option', { name: 'Avertissement' }));
      expect(new URLSearchParams(router.state.location.search).get('severity')).toBe('warning');
      expect(screen.getByRole('button', { name: 'Close {{value}} {"value":"Avertissement"}' })).toBeInTheDocument();
      expect(screen.queryByText(productpage)).not.toBeInTheDocument();

      await act(async () => {
        await router.navigate('/');
      });
      warningLabel = 'Warning';
      await userEvent.click(screen.getByRole('link', { name: 'Troubleshooting' }));
      expect(await screen.findByText(ratings)).toBeInTheDocument();
      expect(screen.getByRole('button', { name: 'Close {{value}} {"value":"Warning"}' })).toBeInTheDocument();
      expect(screen.queryByText(productpage)).not.toBeInTheDocument();

      warningLabel = 'Avertissement';
      await act(async () => {
        await router.navigate('/troubleshooting?severity=Warning&severity=Avertissement&severity=warning');
      });
      expect(screen.getAllByRole('button', { name: 'Close {{value}} {"value":"Avertissement"}' })).toHaveLength(1);
      expect(screen.getByText(ratings)).toBeInTheDocument();
      expect(screen.queryByText(productpage)).not.toBeInTheDocument();
    } finally {
      translation.mockRestore();
      setRouter([{ path: '/', element: <></> }], '/');
    }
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
    const activeHideRules = within(screen.getByTestId('troubleshooting-active-hide-rules'));
    expect(activeHideRules.getByText('Unhealthy data plane resource')).toBeInTheDocument();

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
    const details = within(await screen.findByRole('dialog', { name: 'Problem details' }));
    expect(details.getByText('High HTTP 5xx error rate')).toBeInTheDocument();
    expect(details.getByRole('heading', { name: 'Impact' })).toBeInTheDocument();
    expect(details.getByText('Requests to productpage are failing')).toBeInTheDocument();
    expect(details.getByText('Unhealthy data plane resource')).toBeInTheDocument();
    expect(details.queryByRole('heading', { name: 'Validation checks' })).not.toBeInTheDocument();
  });

  it('builds validation details on open and shows messages above their code and optional path', async () => {
    const problem = {
      ...sampleProblems[0],
      checks: [
        { code: 'KIA1107', message: 'Subset not found', path: 'spec/http[0]' },
        { code: 'KIA0203', message: 'No matching host' }
      ],
      ruleId: 'istio-validation-failed'
    };
    const mapChecks = rstest.spyOn(problem.checks, 'map');
    (API.getAITroubleshooting as Mock).mockResolvedValue({ data: [problem] });

    renderListPage();
    await screen.findByText(problem.title);
    expect(mapChecks).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: 'Problem details' }));
    const details = within(await screen.findByRole('dialog', { name: 'Problem details' }));
    expect(mapChecks).toHaveBeenCalled();
    expect(details.getByRole('heading', { name: 'Validation checks' })).toBeInTheDocument();
    expect(details.queryByRole('heading', { name: 'Impact' })).not.toBeInTheDocument();
    const [subsetCheck, hostCheck] = details.getAllByRole('listitem');
    const message = within(subsetCheck).getByText('Subset not found');
    const metadata = within(subsetCheck).getByText('KIA1107').parentElement;
    expect(message.nextElementSibling).toBe(metadata);
    expect(metadata).toHaveTextContent('KIA1107 · spec/http[0]');
    expect(within(hostCheck).getByText('KIA0203').parentElement).toHaveTextContent(/^KIA0203$/);
    expect(details.getByText('Istio validation error')).toBeInTheDocument();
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

    // Active hide expressions and their bulk action appear together in the toolbar.
    const toolbar = document.getElementById('filter-selection')!;
    const activeBar = within(toolbar).getByTestId('troubleshooting-active-hide-rules');
    expect(activeBar).toHaveTextContent('Hide:');
    expect(activeBar).toHaveTextContent('bookinfo');
    expect(activeBar).toHaveTextContent('Observability');
    expect(within(activeBar).getByRole('button', { name: 'Unhide all' })).toBeInTheDocument();
    expect(within(toolbar).queryByRole('button', { name: 'Clear all filters' })).not.toBeInTheDocument();

    // Unhide namespace bookinfo via chip close button
    fireEvent.click(within(activeBar).getByLabelText('Unhide namespace {{ns}} {"ns":"bookinfo"}'));
    expect(await screen.findByText('Service "productpage" is UNHEALTHY')).toBeInTheDocument();
  });

  it('places each bulk action after its controls and clears filters and hide expressions independently', async () => {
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
    const filters = within(toolbar);
    const hiddenFilters = filters.getByTestId('troubleshooting-active-hide-rules');
    const clearAllFilters = filters.getByRole('button', { name: 'Clear all filters' });
    const unhideAll = within(hiddenFilters).getByRole('button', { name: 'Unhide all' });
    expect(clearAllFilters.parentElement).toHaveClass('pf-m-column-gap-sm');
    expect(hiddenFilters).toHaveClass('pf-m-column-gap-sm');
    expect(clearAllFilters).toHaveClass('pf-m-inline');
    expect(unhideAll).toHaveClass('pf-m-inline');
    expect(toolbar.querySelector('.pf-v6-c-divider')).toBeInTheDocument();
    const severityChip = filters.getByRole('button', { name: 'Close {{value}} {"value":"Warning"}' });
    expect(severityChip.compareDocumentPosition(clearAllFilters) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(clearAllFilters.compareDocumentPosition(hiddenFilters) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(
      within(hiddenFilters)
        .getByText(/bookinfo/)
        .compareDocumentPosition(unhideAll) & Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy();

    fireEvent.click(clearAllFilters);
    expect(await screen.findByText('Prometheus is UNREACHABLE')).toBeInTheDocument();
    expect(filters.queryByRole('button', { name: 'Clear all filters' })).not.toBeInTheDocument();
    expect(store.getState().ai.troubleshooting.hideRules.namespaces).toEqual(['bookinfo']);

    await userEvent.type(filters.getByPlaceholderText('Filter by text substring'), 'Prometheus{enter}');
    fireEvent.click(unhideAll);
    expect(filters.queryByTestId('troubleshooting-active-hide-rules')).not.toBeInTheDocument();
    expect(filters.getByText('Prometheus')).toBeInTheDocument();
    expect(screen.queryByText('Service "productpage" is UNHEALTHY')).not.toBeInTheDocument();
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

  it('applies column preferences from the URL and keeps Problem visible', async () => {
    (API.getAITroubleshooting as Mock).mockResolvedValue({ data: sampleProblems });
    setServerConfig({
      ...originalServerConfig,
      clusters: { east: eastCluster, west: { ...westCluster, accessible: false } }
    });
    setRouter([{ path: '*', element: <TroubleshootingListPage /> }], '/');

    try {
      await router.navigate(
        `/troubleshooting?${URLParam.TROUBLESHOOTING_COLUMN_ORDER}=problem,namespace&${URLParam.TROUBLESHOOTING_HIDDEN_COLUMNS}=resource,problem`
      );
      const store = createStore(testReducer, testState());
      render(
        <Provider store={store}>
          <RouterProvider router={router} />
        </Provider>
      );

      await screen.findByText('Service "productpage" is UNHEALTHY');
      const table = within(document.querySelector('table')!);
      expect(table.getAllByRole('columnheader')[0]).toHaveTextContent('Problem');
      expect(table.queryByRole('columnheader', { name: 'Resource' })).not.toBeInTheDocument();
      expect(table.queryByRole('columnheader', { name: 'Cluster' })).not.toBeInTheDocument();

      const manageColumns = screen.getByRole('button', { name: 'Manage columns' });
      const showHidden = screen.getByTestId('troubleshooting-list-show-ignored');
      expect(showHidden.compareDocumentPosition(manageColumns) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
      await userEvent.click(manageColumns);
      const dialog = within(screen.getByRole('dialog', { name: 'Manage columns' }));
      const problemColumn = dialog.getByRole('checkbox', { name: 'Problem' });
      expect(problemColumn).toBeDisabled();
      expect(problemColumn).toBeChecked();
      expect(dialog.queryByRole('checkbox', { name: 'Cluster' })).not.toBeInTheDocument();

      await userEvent.click(dialog.getByRole('checkbox', { name: 'Resource' }));
      await userEvent.click(dialog.getByRole('button', { name: 'Save' }));
      expect(table.getByRole('columnheader', { name: 'Resource' })).toBeInTheDocument();
      expect(new URLSearchParams(router.state.location.search).has(URLParam.TROUBLESHOOTING_HIDDEN_COLUMNS)).toBe(
        false
      );
    } finally {
      setRouter([{ path: '/', element: <></> }], '/');
    }
  });

  it('renders Cluster column between Category and Namespace, filters by Cluster, and hides by Cluster', async () => {
    (API.getAITroubleshooting as Mock).mockResolvedValue({ data: sampleProblems });
    setServerConfig({ ...originalServerConfig, clusters: { east: eastCluster, west: westCluster } });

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

  it('groups individually hidden problems by title and unhides only the problems in the chip', async () => {
    const title = 'Service needs attention';
    const [productpage, ratings, prometheus] = sampleProblems;
    (API.getAITroubleshooting as Mock).mockResolvedValue({
      data: [{ ...productpage, title }, { ...ratings, title }, prometheus]
    });

    renderListPage({
      ...emptyTroubleshootingHideRules(),
      problemIds: [productpage.id, ratings.id, prometheus.id]
    });

    expect(await screen.findByText('All problems are currently hidden')).toBeInTheDocument();
    const activeBar = within(screen.getByTestId('troubleshooting-active-hide-rules'));
    const chipText = activeBar.getByText(title);
    expect(activeBar.getByText('(2)')).toBeInTheDocument();

    await userEvent.hover(chipText);
    expect(await screen.findByText('east/bookinfo/productpage')).toBeInTheDocument();
    expect(screen.getByText('west/alpha/ratings')).toBeInTheDocument();

    await userEvent.click(activeBar.getByRole('button', { name: /Unhide .*problems with title/ }));
    const table = within(document.querySelector('table')!);
    expect(await table.findAllByText(title)).toHaveLength(2);
    expect(table.queryByText('Prometheus is UNREACHABLE')).not.toBeInTheDocument();
    expect(activeBar.queryByText('(2)')).not.toBeInTheDocument();
    expect(readTroubleshootingHideRules().problemIds).toEqual([prometheus.id]);
  });

  it('shows details for individually hidden problems and supports Unhide all', async () => {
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

    await userEvent.click(within(activeBar).getByRole('button', { name: 'Unhide all' }));
    expect(await screen.findByText('Service "productpage" is UNHEALTHY')).toBeInTheDocument();
    expect(screen.queryByTestId('troubleshooting-active-hide-rules')).not.toBeInTheDocument();
  });

  it('omits Cluster column, Cluster filter, Cluster hide selector option, and Hide cluster action in single-cluster mode', async () => {
    (API.getAITroubleshooting as Mock).mockResolvedValue({ data: sampleProblems });
    setServerConfig({ ...originalServerConfig, clusters: { east: eastCluster } });

    renderListPage();

    expect(await screen.findByText('Service "productpage" is UNHEALTHY')).toBeInTheDocument();
    const table = within(document.querySelector('table')!);
    expect(table.queryByRole('columnheader', { name: 'Cluster' })).not.toBeInTheDocument();

    await userEvent.click(document.getElementById('filter_select_type-toggle')!);
    expect(screen.queryByRole('option', { name: 'Cluster' })).not.toBeInTheDocument();

    await userEvent.click(screen.getByTestId('troubleshooting-hide-kind-toggle'));
    expect(screen.queryByRole('option', { name: 'Cluster' })).not.toBeInTheDocument();

    fireEvent.click(screen.getAllByLabelText('Kebab toggle')[0]);
    expect(await screen.findByText('Hide this problem')).toBeInTheDocument();
    expect(screen.queryByText(/Hide cluster/)).not.toBeInTheDocument();
  });
});
