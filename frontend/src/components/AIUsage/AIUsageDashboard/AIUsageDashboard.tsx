import * as React from 'react';
import { Bullseye, EmptyState, EmptyStateBody, Grid, GridItem, Spinner } from '@patternfly/react-core';
import * as API from 'services/Api';
import { formatTokensInMillions } from 'types/Chatbot';
import type { AIRequestKind, AIUsageResponse, UsageValueKind } from 'types/Chatbot';
import { Chart, ChartAxis, ChartBar, ChartStack, ChartVoronoiContainer } from '@patternfly/react-charts/victory';
import { getLineChartData } from 'components/AIUsage/AIStats/calculationData';
import { onAIResponseReceived } from 'utils/aiEvents';
import { useKialiTranslation } from 'utils/I18nUtils';
import { kialiStyle } from 'styles/StyleUtils';
import { AIUsageDashboardHeader } from './AIUsageDashboardHeader';
import { AIKPI } from 'components/AIUsage/AIStats/AIKPI';
import { AIUsageDashboardTables } from './AIUsageDashboardTables';
import { formatAICost, formatUsageRangeTitle } from './aiUsageDashboardUtils';

const chartBoxStyle = kialiStyle({
  boxSizing: 'border-box',
  height: '360px',
  minWidth: 0,
  overflow: 'visible',
  width: '100%'
});

/** Tracks a container's pixel width. Uses a callback ref so observation starts when the node mounts (e.g. after loading). */
const useContainerWidth = (): [number, (node: HTMLDivElement | null) => void] => {
  const [width, setWidth] = React.useState(0);
  const observerRef = React.useRef<ResizeObserver | null>(null);

  const setNode = React.useCallback((node: HTMLDivElement | null) => {
    observerRef.current?.disconnect();
    observerRef.current = null;
    if (!node) {
      return;
    }
    const measure = (): void => {
      const next = node.offsetWidth || Math.floor(node.getBoundingClientRect().width);
      if (next > 0) {
        setWidth(next);
      }
    };
    measure();
    const observer = new ResizeObserver(entries => {
      const next = Math.floor(entries[0].contentRect.width);
      if (next > 0) {
        setWidth(next);
      }
    });
    observer.observe(node);
    observerRef.current = observer;
  }, []);

  React.useEffect(() => () => observerRef.current?.disconnect(), []);

  return [width, setNode];
};
const getDefaultRange = (window: string): { fromVal: number; toVal: number } => {
  const now = new Date();
  if (window === 'weekly') {
    const to = new Date(now);
    const day = to.getDay();
    const diff = to.getDate() - day + (day === 0 ? -6 : 1);
    to.setDate(diff);
    to.setHours(0, 0, 0, 0);

    const from = new Date(to.getTime() - 4 * 7 * 24 * 60 * 60 * 1000);
    return { fromVal: from.getTime(), toVal: to.getTime() };
  } else {
    const to = new Date(Date.UTC(now.getFullYear(), now.getMonth(), 1, 0, 0, 0, 0));
    const from = new Date(to);
    from.setMonth(to.getMonth() - 4);
    return { fromVal: from.getTime(), toVal: to.getTime() };
  }
};

export const AIUsageDashboard: React.FC = () => {
  const { t } = useKialiTranslation();
  const [lineWidth, lineRef] = useContainerWidth();

  const [summary, setSummary] = React.useState<AIUsageResponse['summary'] | null>(null);
  const [timeSeries, setTimeSeries] = React.useState<AIUsageResponse['timeSeries'] | null>(null);
  const [providersOptions, setProvidersOptions] = React.useState<string[]>([]);
  const [providerVisible, setProviderVisible] = React.useState<string>('All');
  const [topSummary, setTopSummary] = React.useState<AIUsageResponse['topSummary'] | null>(null);

  const [window, setWindow] = React.useState<string>('weekly');
  const [fromVal, setFromVal] = React.useState<number>(() => getDefaultRange('weekly').fromVal);
  const [toVal, setToVal] = React.useState<number>(() => getDefaultRange('weekly').toVal);
  const [limit, setLimit] = React.useState<number>(5);
  const [loading, setLoading] = React.useState<boolean>(true);
  const [error, setError] = React.useState<string>('');
  const [requestKind, setRequestKind] = React.useState<AIRequestKind>('all');
  const [valueKind, setValueKind] = React.useState<UsageValueKind>('cost');

  const getApiRange = React.useCallback((win: string, fVal: number, tVal: number): { from: number; since: number } => {
    if (win === 'weekly') {
      return {
        from: fVal,
        since: tVal + 7 * 24 * 60 * 60 * 1000
      };
    } else {
      const d = new Date(tVal);
      d.setMonth(d.getMonth() + 1);
      return {
        from: fVal,
        since: d.getTime()
      };
    }
  }, []);

  const loadUsage = React.useCallback(
    async (win: string, fVal: number, tVal: number, lim: number): Promise<void> => {
      if (fVal === 0 || tVal === 0) return;
      setLoading(true);
      try {
        const apiRange = getApiRange(win, fVal, tVal);
        const response = await API.getAIUsage(
          undefined,
          undefined,
          undefined,
          requestKind,
          win as 'weekly' | 'monthly',
          Math.floor(apiRange.from / 1000),
          Math.floor(apiRange.since / 1000),
          true, // consumption
          lim
        );
        const aiUsage: AIUsageResponse = response.data;
        setSummary(aiUsage.summary);
        setTimeSeries(aiUsage.timeSeries);
        setProvidersOptions([
          'All',
          ...(aiUsage.summary!.byProvider.map(p => p.provider!).filter(p => p !== undefined) as string[])
        ]);
        setTopSummary(aiUsage.topSummary);
        setError('');
      } catch (err) {
        setError(API.getErrorString(err as any));
      } finally {
        setLoading(false);
      }
    },
    [getApiRange, requestKind]
  );

  React.useEffect(() => {
    void loadUsage(window, fromVal, toVal, limit);
  }, [loadUsage, window, fromVal, toVal, limit]);

  React.useEffect(() => {
    return onAIResponseReceived(() => void loadUsage(window, fromVal, toVal, limit));
  }, [loadUsage, window, fromVal, toVal, limit]);

  const handleWindowChange = (newWindow: string): void => {
    setWindow(newWindow);
    const { fromVal: defaultFrom, toVal: defaultTo } = getDefaultRange(newWindow);
    setFromVal(defaultFrom);
    setToVal(defaultTo);
  };

  const {
    colorScale: lineColorScale,
    legend: lineLegend,
    seriesData,
    xTickValues
  } = React.useMemo(
    () => getLineChartData(timeSeries, providerVisible, providersOptions, 'totalTokens', valueKind),
    [timeSeries, providerVisible, providersOptions, valueKind]
  );

  const chartWidth = Math.max(0, lineWidth);

  // We need to find the currency to use for formatting
  const currency = React.useMemo(() => {
    if (!summary || summary.byProvider.length === 0) return 'USD';
    const totalRow = summary.byProvider.find(p => p.provider === 'total');
    return totalRow?.cost?.currency || 'USD';
  }, [summary]);

  const rangeTitle = React.useMemo(() => formatUsageRangeTitle(t, window, fromVal, toVal), [t, window, fromVal, toVal]);

  const emptyState = (
    <EmptyState headingLevel="h4" titleText={t('No usage stats yet')}>
      <EmptyStateBody>{t('This view will populate after you use Chat AI.')}</EmptyStateBody>
    </EmptyState>
  );

  const errorState = (
    <EmptyState headingLevel="h4" titleText={t('Unable to load usage stats')}>
      <EmptyStateBody>{error}</EmptyStateBody>
    </EmptyState>
  );

  return (
    <div>
      <AIUsageDashboardHeader
        fromVal={fromVal}
        onRangeChange={(newFrom, newTo) => {
          setFromVal(newFrom);
          setToVal(newTo);
        }}
        onRequestKindChange={setRequestKind}
        onValueKindChange={setValueKind}
        onWindowChange={handleWindowChange}
        requestKind={requestKind}
        title={rangeTitle}
        toVal={toVal}
        valueKind={valueKind}
        window={window}
      />
      <Grid hasGutter>
        {loading ? (
          <Bullseye data-test="session-token-stats-loading">
            <Spinner size="xl" />
          </Bullseye>
        ) : error ? (
          errorState
        ) : summary && summary.byProvider.length === 0 ? (
          emptyState
        ) : (
          <>
            <GridItem span={12}>
              <AIKPI
                metric="totalTokens"
                onProviderChange={setProviderVisible}
                showTokens
                summary={summary ?? { byModel: [], byProvider: [] }}
                valueKind={valueKind}
              />
            </GridItem>
            <GridItem span={12}>
              <div className={chartBoxStyle} ref={lineRef} data-test="ai-usage-dashboard-chart">
                {seriesData.length > 0 && chartWidth > 0 && (
                  <Chart
                    ariaDesc={valueKind === 'cost' ? t('AI cost over time') : t('AI tokens over time')}
                    ariaTitle={valueKind === 'cost' ? t('Cost time series') : t('Token time series')}
                    colorScale={lineColorScale}
                    containerComponent={
                      <ChartVoronoiContainer
                        constrainToVisibleArea
                        labels={({ datum }) =>
                          datum.y != null
                            ? `${datum.name}: ${
                                valueKind === 'cost' ? formatAICost(datum.y, currency) : formatTokensInMillions(datum.y)
                              }`
                            : ''
                        }
                      />
                    }
                    height={360}
                    legendData={lineLegend}
                    legendOrientation="horizontal"
                    legendPosition="bottom"
                    padding={{ bottom: 90, left: 70, right: 30, top: 20 }}
                    width={chartWidth}
                  >
                    <ChartAxis
                      tickValues={xTickValues}
                      tickFormat={(tick, i) => (i % Math.max(1, Math.floor(xTickValues.length / 12)) === 0 ? tick : '')}
                      style={{ tickLabels: { angle: -30, fontSize: 8 } }}
                    />
                    <ChartAxis
                      dependentAxis
                      showGrid
                      tickFormat={tick =>
                        valueKind === 'cost'
                          ? formatAICost(tick as number, currency)
                          : formatTokensInMillions(tick as number)
                      }
                    />
                    <ChartStack>
                      {seriesData.map(points => (
                        <ChartBar key={points[0]?.name ?? 'bar'} data={points} />
                      ))}
                    </ChartStack>
                  </Chart>
                )}
              </div>
            </GridItem>
            <GridItem span={12}>
              <AIUsageDashboardTables
                limit={limit}
                onLimitChange={setLimit}
                summary={topSummary}
                valueKind={valueKind}
              />
            </GridItem>
          </>
        )}
      </Grid>
    </div>
  );
};
