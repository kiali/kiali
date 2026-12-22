import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { Provider } from 'react-redux';
import * as API from '../../../services/Api';
import type { WorkloadPodLogsProps } from '../WorkloadPodLogs';
import { WorkloadPodLogsComponent } from '../WorkloadPodLogs';
import { store } from '../../../store/ConfigStore';

const defaultProps = (): WorkloadPodLogsProps => ({
  colorScheme: '',
  kiosk: '',
  systemAppearanceRevision: 0,
  lastRefreshAt: 200,
  timeRange: {},
  tracingIntegration: false,
  namespace: 'namespace',
  workload: 'workload',
  pods: [
    {
      name: 'testingpod',
      createdAt: 'anytime',
      createdBy: [],
      status: 'any',
      appLabel: false,
      versionLabel: false,
      containers: [{ name: 'busybox', image: 'busybox:v1', isProxy: false, isAmbient: false, isReady: true }],
      istioContainers: [{ name: 'istio-proxy', image: 'istio:latest', isProxy: true, isAmbient: false, isReady: true }],
      serviceAccountName: 'namespace-testingpod'
    }
  ]
});

describe('WorkloadPodLogsComponent', () => {
  beforeEach(() => {
    rstest.spyOn(API, 'getPodLogs').mockResolvedValue({ data: {} } as any);
    rstest.spyOn(API, 'getWorkloadSpans').mockResolvedValue({ data: [] } as any);
  });

  afterEach(() => {
    rstest.restoreAllMocks();
  });

  it('renders', async () => {
    const { container } = render(
      <Provider store={store}>
        <WorkloadPodLogsComponent {...defaultProps()} />
      </Provider>
    );
    expect(container).toBeTruthy();
    await waitFor(() => expect(API.getPodLogs).toHaveBeenCalled());
  });

  it('renders a kebab toggle dropdown', () => {
    render(
      <Provider store={store}>
        <WorkloadPodLogsComponent {...defaultProps()} />
      </Provider>
    );

    expect(screen.getByTestId('log-actions-dropdown')).toBeInTheDocument();
  });

  it('renders a log level action in the kebab', async () => {
    const user = userEvent.setup();

    render(
      <Provider store={store}>
        <WorkloadPodLogsComponent {...defaultProps()} />
      </Provider>
    );
    await user.click(screen.getByTestId('log-actions-dropdown'));
    expect(document.getElementById('setLogLevelDebug')).toBeInTheDocument();
  });

  it('does not render log level actions in the kebab when proxy not present', async () => {
    const user = userEvent.setup();

    const props = defaultProps();
    props.pods[0].istioContainers = [];
    render(
      <Provider store={store}>
        <WorkloadPodLogsComponent {...props} />
      </Provider>
    );
    await user.click(screen.getByTestId('log-actions-dropdown'));
    expect(document.getElementById('setLogLevelDebug')).not.toBeInTheDocument();
  });

  it('calls set log level when action selected', async () => {
    const user = userEvent.setup();

    const spy = rstest.spyOn(API, 'setPodEnvoyProxyLogLevel').mockResolvedValue({ data: {} } as any);

    render(
      <Provider store={store}>
        <WorkloadPodLogsComponent {...defaultProps()} />
      </Provider>
    );
    await user.click(screen.getByTestId('log-actions-dropdown'));
    await user.click(document.getElementById('setLogLevelDebug')!);
    expect(spy).toHaveBeenCalled();
  });
});
