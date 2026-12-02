import { ChatAIActions } from 'actions/ChatAIActions';
import * as API from 'services/Api';
import { invalidateTroubleshootingScans, loadTroubleshootingScan } from 'services/AiTroubleshooting';
import type { TroubleshootingProblem } from 'types/Chatbot';

describe('loadTroubleshootingScan', () => {
  afterEach(() => {
    rstest.restoreAllMocks();
    invalidateTroubleshootingScans();
  });

  it('stores problems from the API response', async () => {
    const problems: TroubleshootingProblem[] = [
      {
        category: 'data_plane',
        id: 'dp-default-bookinfo-workload-reviews',
        impact: 'Reviews workload is unhealthy',
        namespace: 'bookinfo',
        problem: 'health is DEGRADED',
        resource: { kind: 'Deployment', name: 'reviews', namespace: 'bookinfo', type: 'workload' },
        ruleId: 'dp-resource-unhealthy',
        severity: 'warning',
        target: 'Workload (Deployment): bookinfo/reviews',
        title: 'Workload "reviews" is DEGRADED'
      }
    ];
    rstest.spyOn(API, 'getAITroubleshooting').mockResolvedValue({ data: problems } as any);
    const dispatch = rstest.fn();

    await loadTroubleshootingScan(dispatch);

    expect(dispatch).toHaveBeenCalledWith(ChatAIActions.setTroubleshootingProblems(problems));
  });

  it('discards responses after the scan session is invalidated', async () => {
    let resolveRequest: ((value: { data: unknown }) => void) | undefined;
    rstest.spyOn(API, 'getAITroubleshooting').mockImplementation(
      () =>
        new Promise(resolve => {
          resolveRequest = resolve;
        }) as any
    );
    const dispatch = rstest.fn();

    const pending = loadTroubleshootingScan(dispatch);
    invalidateTroubleshootingScans();
    resolveRequest?.({
      data: [
        {
          category: 'data_plane',
          id: 'stale',
          impact: 'Stale',
          problem: 'Previous user issue',
          ruleId: 'dp-resource-unhealthy',
          target: 'reviews',
          title: 'Previous user issue'
        }
      ]
    });
    await pending;

    expect(dispatch).not.toHaveBeenCalled();
  });

  it('discards errors after the scan session is invalidated', async () => {
    let rejectRequest: ((reason?: unknown) => void) | undefined;
    rstest.spyOn(API, 'getAITroubleshooting').mockImplementation(
      () =>
        new Promise((_resolve, reject) => {
          rejectRequest = reject;
        }) as any
    );
    const dispatch = rstest.fn();

    const pending = loadTroubleshootingScan(dispatch);
    invalidateTroubleshootingScans();
    rejectRequest?.({ response: { data: { error: 'stale' } } });
    await pending;

    expect(dispatch).not.toHaveBeenCalled();
  });

  it('deduplicates concurrent in-flight scan calls within the same session', async () => {
    let resolveRequest: ((value: { data: unknown }) => void) | undefined;
    const spy = rstest.spyOn(API, 'getAITroubleshooting').mockImplementation(
      () =>
        new Promise(resolve => {
          resolveRequest = resolve;
        }) as any
    );
    const dispatch = rstest.fn();

    const first = loadTroubleshootingScan(dispatch);
    const second = loadTroubleshootingScan(dispatch);

    expect(spy).toHaveBeenCalledTimes(1);
    resolveRequest?.({ data: [] });
    await Promise.all([first, second]);

    expect(dispatch).toHaveBeenCalledTimes(1);
  });
});
