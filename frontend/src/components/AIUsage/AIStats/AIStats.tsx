import * as React from 'react';
import { Card, CardBody, CardTitle, EmptyState, EmptyStateBody, Grid, GridItem } from '@patternfly/react-core';
import type { AIUsageResponse, ChatSessionUsageBudget, UsageValueKind } from 'types/Chatbot';
import { formatCost, formatTokensInMillions } from 'types/Chatbot';
import {
  Chart,
  ChartAxis,
  ChartBar,
  ChartDonut,
  ChartGroup,
  ChartLine,
  ChartStack,
  ChartThreshold,
  ChartVoronoiContainer
} from '@patternfly/react-charts/victory';
import { getDonutDataBy, getLineChartData, getStackThresholdChartData } from './calculationData';
import { useKialiTranslation } from 'utils/I18nUtils';
import { AIKPI } from './AIKPI';
import { AIStatsHeader } from './AIStatsHeader';
import type { DurationInSeconds } from 'types/Common';
import { PFSpacer } from 'styles/PfSpacer';
import { kialiStyle } from 'styles/StyleUtils';
import { PFColors } from 'components/Pf/PfColors';

const chartsStyle = kialiStyle({
  marginTop: PFSpacer.md,
  paddingBottom: PFSpacer.lg,
  paddingLeft: PFSpacer.lg,
  paddingRight: PFSpacer.lg
});

const chartBoxStyle = kialiStyle({
  height: '280px',
  minWidth: 0,
  overflow: 'hidden',
  width: '100%'
});

const donutBoxStyle = kialiStyle({
  alignItems: 'center',
  display: 'flex',
  height: '280px',
  justifyContent: 'center',
  marginLeft: 'auto',
  marginRight: 'auto',
  maxWidth: '420px',
  minWidth: 0,
  width: '100%'
});

const equalChartCardStyle = kialiStyle({
  display: 'flex',
  flexDirection: 'column',
  height: '100%',
  $nest: {
    '& .pf-v6-c-card__body': {
      display: 'flex',
      flex: 1,
      flexDirection: 'column',
      justifyContent: 'center'
    }
  }
});

/** Tracks a container's pixel width. Uses a callback ref so observation starts when the node mounts. */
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
export type AIStatsProps = {
  budget?: ChatSessionUsageBudget | null;
  hideTimeRange?: boolean;
  onWindowChange?: (window: DurationInSeconds, step: DurationInSeconds) => void;
  summary: AIUsageResponse['summary'] | null;
  timeSeries: AIUsageResponse['timeSeries'] | null;
  valueKind?: UsageValueKind;
  window?: DurationInSeconds;
};

export const AIStats: React.FC<AIStatsProps> = ({
  budget = null,
  hideTimeRange = false,
  onWindowChange,
  summary,
  timeSeries,
  valueKind = 'tokens',
  window = 86400
}) => {
  const { t } = useKialiTranslation();
  const [donutWidth, donutRef] = useContainerWidth();
  const [lineWidth, lineRef] = useContainerWidth();
  const [stackWidth, stackRef] = useContainerWidth();

  const providersOptions = React.useMemo(() => {
    const providers = (summary?.byProvider ?? []).map(p => p.provider).filter((p): p is string => !!p && p !== 'total');
    return ['All', ...providers];
  }, [summary]);
  const providersKey = providersOptions.slice(1).join(',');
  const [selectedProvider, setSelectedProvider] = React.useState<string>('All');
  const [trackedProvidersKey, setTrackedProvidersKey] = React.useState(providersKey);

  // Reset provider filter when the available providers change.
  if (trackedProvidersKey !== providersKey) {
    setTrackedProvidersKey(providersKey);
    setSelectedProvider('All');
  }

  const providerVisible = React.useMemo(() => {
    if (selectedProvider === 'All') {
      return 'All';
    }
    const valid = selectedProvider
      .split(',')
      .map(p => p.trim())
      .filter(p => providersOptions.includes(p));
    return valid.length > 0 ? valid.join(',') : 'All';
  }, [providersOptions, selectedProvider]);

  const handleWindowChange = (newWindow: DurationInSeconds, newStep: DurationInSeconds): void => {
    onWindowChange?.(newWindow, newStep);
  };

  const formatValue = (value: number): string =>
    valueKind === 'cost' ? formatCost(value) : formatTokensInMillions(value);

  const {
    colorScale: donutColorScale,
    data,
    legend,
    total
  } = React.useMemo(
    () => getDonutDataBy(summary, providerVisible, providersOptions, 'totalTokens', valueKind === 'cost'),
    [summary, valueKind, providerVisible, providersOptions]
  );

  const {
    colorScale: lineColorScale,
    legend: lineLegend,
    seriesData,
    xTickValues
  } = React.useMemo(
    () => getLineChartData(timeSeries, providerVisible, providersOptions, 'totalTokens', valueKind),
    [timeSeries, providerVisible, providersOptions, valueKind]
  );

  const thresholdY = valueKind === 'cost' ? (budget?.max_cost ?? 0) : (budget?.max_tokens ?? 0);
  const {
    colorScale: stackColorScale,
    legend: stackLegend,
    maxY: stackMaxY,
    seriesData: stackSeries,
    thresholdData,
    xTickValues: stackTicks
  } = React.useMemo(
    () =>
      getStackThresholdChartData(timeSeries, providerVisible, providersOptions, 'totalTokens', thresholdY, valueKind),
    [timeSeries, providerVisible, providersOptions, thresholdY, valueKind]
  );
  const stackLegendData = [...stackLegend, ...(thresholdData.length > 0 ? [{ name: t('Budget threshold') }] : [])];

  const hasProviderData = (summary?.byProvider ?? []).some(
    p => p.provider !== 'total' && (p.totalTokens > 0 || (p.cost?.total ?? 0) > 0)
  );

  if (!summary || !hasProviderData) {
    return (
      <EmptyState headingLevel="h4" titleText={t('No historical usage yet')}>
        <EmptyStateBody>{t('This view will populate after Chat AI usage is recorded for your user.')}</EmptyStateBody>
      </EmptyState>
    );
  }

  return (
    <div data-test="ai-user-metrics-charts">
      <Grid hasGutter className={chartsStyle}>
        <GridItem span={12}>
          <AIStatsHeader
            heading={
              hideTimeRange
                ? t(timeSeries?.window === 'monthly' ? 'Your monthly usage' : 'Your weekly usage')
                : t('Consumption of LLM')
            }
            hideTimeRange={hideTimeRange}
            onWindowChange={handleWindowChange}
            window={window}
          />
        </GridItem>
        {/* KPI row alone, then equal-height chart pairs so short cards are not beside tall ones. */}
        <GridItem span={12}>
          <AIKPI
            metric="totalTokens"
            onProviderChange={setSelectedProvider}
            summary={summary ?? { byModel: [], byProvider: [] }}
            valueKind={valueKind}
          />
        </GridItem>
        <GridItem span={12} lg={5}>
          <Card className={equalChartCardStyle} isCompact>
            <CardTitle>{t('Usage by provider')}</CardTitle>
            <CardBody>
              <div className={donutBoxStyle} data-test="ai-usage-by-provider-chart" ref={donutRef}>
                {data.length > 0 && donutWidth > 0 && (
                  <ChartDonut
                    ariaTitle={t('Usage by provider')}
                    colorScale={donutColorScale}
                    constrainToVisibleArea
                    data={data}
                    height={220}
                    labels={({ datum }) => `${datum.x}: ${formatValue(datum.y)}`}
                    legendData={legend}
                    legendOrientation="vertical"
                    subTitle={valueKind === 'cost' ? t('Cost') : t('Tokens (M)')}
                    title={formatValue(total)}
                    width={donutWidth}
                  />
                )}
              </div>
            </CardBody>
          </Card>
        </GridItem>
        <GridItem span={12} lg={7}>
          <Card className={equalChartCardStyle} isCompact data-test="ai-usage-line-chart">
            <CardTitle>{t('Usage over time')}</CardTitle>
            <CardBody>
              <div className={chartBoxStyle} ref={lineRef}>
                {seriesData.length > 0 && lineWidth > 0 && (
                  <Chart
                    ariaDesc={t('Usage over time')}
                    ariaTitle={t('Usage over time')}
                    colorScale={lineColorScale}
                    containerComponent={
                      <ChartVoronoiContainer
                        constrainToVisibleArea
                        labels={({ datum }) => (datum.y != null ? `${datum.name}: ${formatValue(datum.y)}` : '')}
                      />
                    }
                    height={250}
                    legendData={lineLegend}
                    legendOrientation="horizontal"
                    legendPosition="bottom"
                    padding={{ bottom: 80, left: 70, right: 30, top: 20 }}
                    width={lineWidth}
                  >
                    <ChartAxis
                      style={{ tickLabels: { angle: -30, fontSize: 8 } }}
                      tickFormat={(tick, i) => (i % Math.max(1, Math.floor(xTickValues.length / 8)) === 0 ? tick : '')}
                      tickValues={xTickValues}
                    />
                    <ChartAxis dependentAxis showGrid tickFormat={(tick: number) => formatValue(tick)} />
                    <ChartGroup>
                      {seriesData.map(points => (
                        <ChartLine key={points[0]?.name ?? 'line'} data={points} />
                      ))}
                    </ChartGroup>
                  </Chart>
                )}
              </div>
            </CardBody>
          </Card>
        </GridItem>
        <GridItem span={12}>
          <Card className={equalChartCardStyle} isCompact data-test="ai-weekly-budget-chart">
            <CardTitle>{t('Usage versus budget')}</CardTitle>
            <CardBody>
              <div className={chartBoxStyle} ref={stackRef}>
                {stackSeries.length > 0 && stackWidth > 0 && (
                  <Chart
                    ariaDesc={t('Usage versus budget')}
                    ariaTitle={t('Usage versus budget')}
                    colorScale={stackColorScale}
                    containerComponent={
                      <ChartVoronoiContainer
                        constrainToVisibleArea
                        labels={({ datum }) => (datum.y != null ? `${datum.name}: ${formatValue(datum.y)}` : '')}
                      />
                    }
                    height={250}
                    legendData={stackLegendData}
                    legendOrientation="horizontal"
                    legendPosition="bottom"
                    maxDomain={{ y: stackMaxY * 1.1 || 1 }}
                    padding={{ bottom: 80, left: 70, right: 30, top: 20 }}
                    width={stackWidth}
                  >
                    <ChartAxis style={{ tickLabels: { angle: -30, fontSize: 8 } }} tickValues={stackTicks} />
                    <ChartAxis dependentAxis showGrid tickFormat={(tick: number) => formatValue(tick)} />
                    <ChartStack>
                      {stackSeries.map(points => (
                        <ChartBar key={points[0]?.name ?? 'bar'} data={points} />
                      ))}
                    </ChartStack>
                    {thresholdData.length > 0 && (
                      <ChartThreshold data={thresholdData} style={{ data: { stroke: PFColors.Danger } }} />
                    )}
                  </Chart>
                )}
              </div>
            </CardBody>
          </Card>
        </GridItem>
      </Grid>
    </div>
  );
};
