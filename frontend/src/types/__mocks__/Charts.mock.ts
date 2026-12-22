import type { ChartModel } from 'types/Dashboards';
import type { Labels, Metric } from 'types/Metrics';
import type { LabelsInfo } from 'utils/TimeSeriesUtils';

const t0 = 1556802000;
const increment = 60;

type SeriesDef = { labels?: Labels; name: string; stat?: string };

/** Builds metrics with placeholder datapoints (used by TimeSeriesUtils tests). */
export const genSeries = (defs: SeriesDef[]): Metric[] =>
  defs.map(def => ({
    datapoints: [[0, 0]],
    labels: def.labels || {},
    name: def.name,
    stat: def.stat
  }));

export const empty: ChartModel = {
  metrics: [],
  name: 'Empty metric chart',
  spans: 6,
  startCollapsed: false,
  unit: 'bytes'
};

export const metric: ChartModel = {
  metrics: [
    {
      datapoints: [
        [t0, 50.4],
        [t0 + increment, 48.2],
        [t0 + 2 * increment, 42.0]
      ],
      labels: {},
      name: 'Metric chart'
    }
  ],
  name: 'Metric chart',
  spans: 6,
  startCollapsed: false,
  unit: 'bytes'
};

export const histogram: ChartModel = {
  metrics: [
    {
      datapoints: [
        [t0, 50.4],
        [t0 + increment, 48.2],
        [t0 + 2 * increment, 42.0]
      ],
      labels: {},
      name: 'Metric chart',
      stat: 'avg'
    },
    {
      datapoints: [
        [t0, 150.4],
        [t0 + increment, 148.2],
        [t0 + 2 * increment, 142.0]
      ],
      labels: {},
      name: 'Metric chart',
      stat: '0.99'
    }
  ],
  name: 'Histogram chart',
  spans: 6,
  startCollapsed: false,
  unit: 'bytes'
};

export const emptyLabels: LabelsInfo = {
  values: new Map()
};

export const labelsWithPrettifier: LabelsInfo = {
  prettifier: (k: string, v: string): string => {
    if (k === 'code' && v === '200') {
      return 'OK';
    }
    if (k === 'code' && v === '204') {
      return 'No content';
    }
    return v;
  },
  values: new Map([
    [
      'code',
      {
        '200': true,
        '204': true,
        foobar: true,
        foobaz: false
      }
    ]
  ])
};

export const metricWithLabels: ChartModel = {
  metrics: [
    {
      datapoints: [[0, 0]],
      labels: { code: '200' },
      name: 'Metric'
    },
    {
      datapoints: [[0, 0]],
      labels: { code: '204' },
      name: 'Metric'
    },
    {
      datapoints: [[0, 0]],
      labels: { code: 'foobar' },
      name: 'Metric'
    },
    {
      datapoints: [[0, 0]],
      labels: { code: 'foobaz' },
      name: 'Metric'
    }
  ],
  name: 'Metric chart',
  spans: 6,
  startCollapsed: false,
  unit: 'bytes'
};
