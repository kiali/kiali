import { waitFor } from '@testing-library/react';
import * as History from '../History';
import { HistoryManager, URLParam } from '../History';

const searchParams = (): URLSearchParams => new URLSearchParams(History.router.state.location.search);

describe('HistoryManager URL navigation', () => {
  beforeEach(async () => {
    History.setRouter([{ path: '/graph/namespaces', element: <></> }], '/');
    await History.navigateApp('/graph/namespaces?duration=60', { replace: true });
  });

  afterEach(() => {
    History.setRouter([{ path: '/', element: <></> }], '/');
  });

  it('setParam updates the query string via router.navigate (no flushSync)', async () => {
    HistoryManager.setParam(URLParam.DURATION, '120');

    await waitFor(() => {
      expect(searchParams().get('duration')).toBe('120');
    });
  });

  it('deleteParam removes a query param via router.navigate (no flushSync)', async () => {
    await History.navigateApp('/graph/namespaces?duration=60&refresh=30', { replace: true });

    HistoryManager.deleteParam(URLParam.REFRESH_INTERVAL);

    await waitFor(() => {
      expect(searchParams().get('refresh')).toBeNull();
      expect(searchParams().get('duration')).toBe('60');
    });
  });
});
