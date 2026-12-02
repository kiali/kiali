import { act, render, screen, waitFor } from '@testing-library/react';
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

  it('loads troubleshooting scan on mount and refreshes on refreshTick', async () => {
    (API.getAITroubleshooting as Mock)
      .mockResolvedValueOnce({ data: [makeProblem('svc-1', 'critical')] })
      .mockResolvedValueOnce({ data: [makeProblem('svc-1', 'critical'), makeProblem('svc-2', 'warning')] });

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

    await act(async () => {
      triggerRefresh();
    });

    await waitFor(() => {
      expect(API.getAITroubleshooting).toHaveBeenCalledTimes(2);
    });
    expect(await screen.findByTestId('overview-troubleshooting-warning')).toHaveTextContent('1');
  });
});
