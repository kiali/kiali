import { http, HttpResponse } from 'msw/http';
import { GraphDataSource, EMPTY_GRAPH_DATA } from '../GraphDataSource';
import { DefaultTrafficRates, GraphType } from '../../types/Graph';
import { createTestMswServer, startTestMswServer } from '../../test-utils/mswServer';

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

const server = createTestMswServer();

describe('GraphDataSource', () => {
  beforeAll(() => {
    startTestMswServer(server);
  });

  afterEach(() => {
    server.resetHandlers();
  });

  afterAll(() => {
    server.close();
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

  it('informs data loading is starting', () => {
    server.use(http.get('*/api/namespaces/graph', () => HttpResponse.json(GRAPH_EMPTY_RESPONSE)));
    const ds = new GraphDataSource();

    const mockLoadStartCallback = rstest.fn();
    ds.on('loadStart', mockLoadStartCallback);

    ds.fetchGraphData(FETCH_PARAMS);

    expect(ds.isLoading).toBeTruthy();
    expect(mockLoadStartCallback).toHaveBeenCalledWith(true, FETCH_PARAMS);
  });

  it('informs data loading succeeded', () => {
    server.use(http.get('*/api/namespaces/graph', () => HttpResponse.json(GRAPH_EMPTY_RESPONSE)));
    const ds = new GraphDataSource();

    return new Promise<void>(resolve => {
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

      ds.fetchGraphData(FETCH_PARAMS);
    });
  });

  it('informs data loading failed', () => {
    server.use(
      http.get('*/api/namespaces/graph', () => HttpResponse.json({ error: 'foo bar', FETCH_PARAMS }, { status: 500 }))
    );
    const ds = new GraphDataSource();

    return new Promise<void>(resolve => {
      ds.on('fetchError', errorMsg => {
        expect(ds.isLoading).toBeFalsy();
        expect(ds.isError).toBeTruthy();
        expect(ds.errorMessage).toEqual('foo bar');
        expect(errorMsg).toEqual('Cannot load the graph: foo bar');
        expect(ds.fetchParameters).toEqual(FETCH_PARAMS);

        resolve();
      });

      ds.fetchGraphData(FETCH_PARAMS);
    });
  });
});
