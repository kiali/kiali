import { ChatAIActions } from 'actions/ChatAIActions';
import * as API from 'services/Api';
import { invalidateTroubleshootingScans, loadTroubleshootingScan } from 'services/AiTroubleshooting';

describe('loadTroubleshootingScan', () => {
  afterEach(() => {
    rstest.restoreAllMocks();
    invalidateTroubleshootingScans();
  });

  it('stores issues from the API response', async () => {
    const issues = [
      {
        category: 'data_plane',
        id: 'dp-1',
        problem: 'Reviews is unhealthy',
        subProblems: []
      }
    ];
    rstest.spyOn(API, 'getAITroubleshooting').mockResolvedValue({ data: issues } as any);
    const dispatch = rstest.fn();

    await loadTroubleshootingScan(dispatch);

    expect(dispatch).toHaveBeenCalledWith(ChatAIActions.setTroubleshootingIssues(issues));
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
          problem: 'Previous user issue',
          subProblems: []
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
});
