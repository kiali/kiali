import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import type { Mock } from '@rstest/core';
import { Provider } from 'react-redux';
import { MemoryRouter } from 'react-router';
import { createStore } from 'redux';

import type { KialiAppAction } from 'actions/KialiAppAction';
import { triggerRefresh } from 'hooks/refresh';
import { AiTroubleshootingStateReducer, INITIAL_TROUBLESHOOTING_STATE } from 'reducers/ChatAIState';
import * as API from 'services/Api';
import { invalidateTroubleshootingScans } from 'services/AiTroubleshooting';
import type { TroubleshootingAIState } from 'store/Store';
import type { TroubleshootingProblem } from 'types/Chatbot';
import { TroubleshootingStats } from '../TroubleshootingStats';

rstest.mock('services/Api', () => ({
  getAITroubleshooting: rstest.fn(),
  getErrorString: rstest.fn(() => 'Unable to load')
}));

type TestState = {
  ai: {
    troubleshooting: TroubleshootingAIState;
  };
  globalState: { kiosk: string };
  userSettings: { refreshInterval: number };
};

const makeProblem = (id: string, severity: 'critical' | 'warning'): TroubleshootingProblem => ({
  category: 'data_plane',
  id,
  impact: `${id} impact`,
  namespace: 'bookinfo',
  problem: `${id} problem`,
  resource: { kind: 'Service', name: id, namespace: 'bookinfo', type: 'service' },
  ruleId: 'dp-resource-unhealthy',
  severity,
  target: `Service: bookinfo/${id}`,
  title: `${id} title`
});

const testReducer = (
  state: TestState = {
    ai: { troubleshooting: INITIAL_TROUBLESHOOTING_STATE },
    globalState: { kiosk: '' },
    userSettings: { refreshInterval: 0 }
  },
  action: KialiAppAction
): TestState => ({
  ...state,
  ai: {
    troubleshooting: AiTroubleshootingStateReducer(state.ai.troubleshooting, action)
  }
});

describe('TroubleshootingStats', () => {
  beforeEach(() => {
    rstest.clearAllMocks();
    invalidateTroubleshootingScans();
  });

  it('loads troubleshooting scan on mount and ignores Overview refresh ticks', async () => {
    (API.getAITroubleshooting as Mock).mockResolvedValue({ data: [makeProblem('svc-1', 'critical')] });

    const store = createStore(testReducer);
    render(
      <Provider store={store}>
        <MemoryRouter>
          <TroubleshootingStats />
        </MemoryRouter>
      </Provider>
    );

    expect(await screen.findByTestId('overview-troubleshooting-critical')).toHaveTextContent('1');
    expect(screen.queryByTestId('overview-troubleshooting-warning')).not.toBeInTheDocument();
    expect(API.getAITroubleshooting).toHaveBeenCalledTimes(1);

    triggerRefresh();

    await waitFor(() => {
      expect(API.getAITroubleshooting).toHaveBeenCalledTimes(1);
    });
  });

  it('reloads the scan from the error Try again control', async () => {
    (API.getAITroubleshooting as Mock)
      .mockRejectedValueOnce(new Error('boom'))
      .mockResolvedValueOnce({ data: [makeProblem('svc-1', 'critical'), makeProblem('svc-2', 'warning')] });

    const store = createStore(testReducer);
    render(
      <Provider store={store}>
        <MemoryRouter>
          <TroubleshootingStats />
        </MemoryRouter>
      </Provider>
    );

    expect(await screen.findByText('Troubleshooting problems could not be loaded')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /try again/i }));

    expect(await screen.findByTestId('overview-troubleshooting-critical')).toHaveTextContent('1');
    expect(await screen.findByTestId('overview-troubleshooting-warning')).toHaveTextContent('1');
    expect(API.getAITroubleshooting).toHaveBeenCalledTimes(2);
  });
});
