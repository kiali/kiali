import * as API from '../Api';
import { GraphDataSource, EMPTY_GRAPH_DATA } from '../GraphDataSource';
import { DefaultTrafficRates, GraphType } from '../../types/Graph';

const GRAPH_EMPTY_RESPONSE = {
  timestamp: 1581459185,
  duration: 60,
  graphType: 'versionedApp',
  elements: {
    nodes: [],
    edges: []
  }
};
const FETCH_PARAMS = {
  duration: 10,
  edgeLabels: [],
  graphType: GraphType.VERSIONED_APP,
  includeHealth: false,
  includeLabels: false,
  injectServiceNodes: false,
  namespaces: [{ name: 'foo' }],
  queryTime: 0,
  showIdleEdges: false,
  showIdleNodes: false,
  showOperationNodes: false,
  showSecurity: false,
  showVirtualServices: false,
  showWaypoints: false,
  trafficRates: DefaultTrafficRates
};

describe('GraphDataSource', () => {
  afterEach(() => {
    rstest.restoreAllMocks();
  });

  it('has an initial well known state', () => {
    const ds = new GraphDataSource();

    expect(ds.errorMessage).toBeFalsy();
    expect(ds.isError).toBeFalsy();
    expect(ds.isLoading).toBeFalsy();
    expect(ds.graphData).toEqual(EMPTY_GRAPH_DATA);
    expect(ds.graphDuration).toBe(0);
    expect(ds.graphTimestamp).toBe(0);
  });

  it('informs data loading is starting', async () => {
    let resolveGraph!: (value: any) => void;
    rstest.spyOn(API, 'getGraphElements').mockReturnValue(
      new Promise<any>(resolve => {
        resolveGraph = resolve;
      })
    );
    const ds = new GraphDataSource();

    const mockLoadStartCallback = rstest.fn();
    ds.on('loadStart', mockLoadStartCallback);

    ds.fetchGraphData(FETCH_PARAMS);

    expect(ds.isLoading).toBeTruthy();
    expect(mockLoadStartCallback).toHaveBeenCalledWith(true, FETCH_PARAMS);

    const fetchDone = new Promise<void>(resolve => {
      ds.on('fetchSuccess', () => resolve());
    });
    resolveGraph({ data: GRAPH_EMPTY_RESPONSE });
    await fetchDone;
    expect(ds.isLoading).toBeFalsy();
  });

  it('informs data loading succeeded', async () => {
    rstest.spyOn(API, 'getGraphElements').mockResolvedValue({ data: GRAPH_EMPTY_RESPONSE } as any);
    const ds = new GraphDataSource();

    const successPromise = new Promise<void>(resolve => {
      ds.on('fetchSuccess', (graphTimestamp, graphDuration, graphData, fetchParams) => {
        expect(ds.isLoading).toBeFalsy();
        expect(ds.isError).toBeFalsy();
        expect(ds.errorMessage).toBeFalsy();
        expect(ds.graphTimestamp).toEqual(GRAPH_EMPTY_RESPONSE.timestamp);
        expect(ds.graphDuration).toEqual(GRAPH_EMPTY_RESPONSE.duration);
        expect(ds.graphData).toEqual(GRAPH_EMPTY_RESPONSE.elements);

        expect(ds.graphTimestamp).toEqual(graphTimestamp);
        expect(ds.graphDuration).toEqual(graphDuration);
        expect(ds.graphData).toEqual(graphData);
        expect(ds.fetchParameters).toEqual(fetchParams);

        resolve();
      });
    });

    ds.fetchGraphData(FETCH_PARAMS);
    await successPromise;
  });

  it('informs data loading failed', async () => {
    rstest.spyOn(API, 'getGraphElements').mockRejectedValue({
      config: { method: 'GET' },
      message: 'Error in Response',
      name: 'ApiError',
      response: {
        config: {},
        data: { error: 'foo bar' },
        headers: null,
        status: 500,
        statusText: 'Internal Server Error'
      }
    });

    const ds = new GraphDataSource();

    const errorPromise = new Promise<void>(resolve => {
      ds.on('fetchError', errorMsg => {
        expect(ds.isLoading).toBeFalsy();
        expect(ds.isError).toBeTruthy();
        expect(ds.errorMessage).toEqual('foo bar');
        expect(errorMsg).toEqual('Cannot load the graph: foo bar');
        expect(ds.fetchParameters).toEqual(FETCH_PARAMS);

        resolve();
      });
    });

    ds.fetchGraphData(FETCH_PARAMS);
    await errorPromise;
  });
});
