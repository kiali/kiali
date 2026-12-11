import { fireEvent, render, screen } from '@testing-library/react';
import { Provider } from 'react-redux';
import { createStore } from 'redux';

import { ChatAIActions } from 'actions/ChatAIActions';
import type { KialiAppAction } from 'actions/KialiAppAction';
import { serverConfig, setServerConfig } from 'config/ServerConfig';
import type { TroubleshootingProblem } from 'types/Chatbot';
import { TroubleshootingFixAction } from '../TroubleshootingFixAction';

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

const baseProblem: TroubleshootingProblem = {
  category: 'data_plane',
  cluster: 'west',
  id: 'dp-west-alpha-service-ratings',
  impact: 'Ratings service is degraded',
  namespace: 'alpha',
  problem: 'health is DEGRADED',
  resource: { kind: 'Service', name: 'ratings', namespace: 'alpha', type: 'service' },
  ruleId: 'dp-resource-unhealthy',
  severity: 'warning',
  suggestedPrompt: 'Why is ratings degraded?',
  target: 'Service: alpha/ratings',
  title: 'Service "ratings" is DEGRADED'
};

const renderFixAction = (problem: TroubleshootingProblem = baseProblem): { dispatched: KialiAppAction[] } => {
  const dispatched: KialiAppAction[] = [];
  const store = createStore(() => ({
    ai: {
      chat: { allowed: true, enabled: true, reviewPromptBeforeSend: false },
      enabled: true
    },
    globalState: { kiosk: '' }
  }));
  const originalDispatch = store.dispatch;
  store.dispatch = (action => {
    dispatched.push(action as KialiAppAction);
    return originalDispatch(action);
  }) as typeof store.dispatch;

  render(
    <Provider store={store}>
      <TroubleshootingFixAction dataTest="ai-troubleshooting-fix-with-ai" problem={problem} />
    </Provider>
  );

  return { dispatched };
};

describe('TroubleshootingFixAction', () => {
  afterEach(() => {
    setServerConfig(originalServerConfig);
  });

  it('omits cluster name from context and prompt in single-cluster mode', () => {
    setServerConfig({ ...originalServerConfig, clusters: { east: eastCluster } });

    const { dispatched } = renderFixAction();
    fireEvent.click(screen.getByRole('button', { name: 'Fix it with AI' }));

    expect(dispatched).toContainEqual(
      ChatAIActions.setPendingPrompt({
        interactionMode: 'troubleshoot',
        intro:
          'We are going to analyze the issue and make a proposal to fix {{problem}}: {{description}}. {"description":"Service: alpha/ratings","problem":"[dp-west-alpha-service-ratings] Service \\"ratings\\" is DEGRADED"} Nothing will be changed without your approval.',
        text: 'Context: User is troubleshooting Service: alpha/ratings. Issue: health is DEGRADED. Impact: Ratings service is degraded.\n\nWhy is ratings degraded?'
      })
    );
  });

  it('adds cluster name to context, intro description, and prompt when isMultiCluster is true', () => {
    setServerConfig({ ...originalServerConfig, clusters: { east: eastCluster, west: westCluster } });

    const { dispatched } = renderFixAction();
    fireEvent.click(screen.getByRole('button', { name: 'Fix it with AI' }));

    expect(dispatched).toContainEqual(
      ChatAIActions.setPendingPrompt({
        interactionMode: 'troubleshoot',
        intro:
          'We are going to analyze the issue and make a proposal to fix {{problem}}: {{description}}. {"description":"Service: alpha/ratings in cluster \'west\'","problem":"[dp-west-alpha-service-ratings] Service \\"ratings\\" is DEGRADED"} Nothing will be changed without your approval.',
        text: "Context: User is troubleshooting Service: alpha/ratings in cluster 'west'. Issue: health is DEGRADED. Impact: Ratings service is degraded.\n\nWhy is ratings degraded?"
      })
    );
  });

  it('falls back to homeCluster when problem.cluster is omitted in multi-cluster mode', () => {
    setServerConfig({ ...originalServerConfig, clusters: { east: eastCluster, west: westCluster } });

    const { cluster: _cluster, ...withoutCluster } = baseProblem;
    const { dispatched } = renderFixAction(withoutCluster);
    fireEvent.click(screen.getByRole('button', { name: 'Fix it with AI' }));

    expect(dispatched).toContainEqual(
      ChatAIActions.setPendingPrompt({
        interactionMode: 'troubleshoot',
        intro:
          'We are going to analyze the issue and make a proposal to fix {{problem}}: {{description}}. {"description":"Service: alpha/ratings in cluster \'east\'","problem":"[dp-west-alpha-service-ratings] Service \\"ratings\\" is DEGRADED"} Nothing will be changed without your approval.',
        text: "Context: User is troubleshooting Service: alpha/ratings in cluster 'east'. Issue: health is DEGRADED. Impact: Ratings service is degraded.\n\nWhy is ratings degraded?"
      })
    );
  });
});
