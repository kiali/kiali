import * as React from 'react';
import {
  Grid,
  GridItem,
  Toolbar,
  ToolbarContent,
  ToolbarItem,
  Title,
  TitleSizes,
  ToolbarGroup
} from '@patternfly/react-core';

import { ToolbarDropdown } from 'components/Dropdown/ToolbarDropdown';
import { formatLastDuration, useKialiTranslation } from 'utils/I18nUtils';

const ALL_DURATION_OPTIONS: { label: string; value: number }[] = [
  { value: 300, label: '5m' },
  { value: 900, label: '15m' },
  { value: 1800, label: '30m' },
  { value: 3600, label: '1h' },
  { value: 10800, label: '3h' },
  { value: 21600, label: '6h' },
  { value: 43200, label: '12h' },
  { value: 86400, label: '1d' },
  { value: 604800, label: '7d' },
  { value: 2592000, label: '30d' }
];

// All candidate step sizes, from finest to coarsest.
const ALL_STEP_OPTIONS: { label: string; value: number }[] = [
  { value: 60, label: '1m' },
  { value: 120, label: '2m' },
  { value: 300, label: '5m' },
  { value: 600, label: '10m' },
  { value: 900, label: '15m' },
  { value: 1800, label: '30m' },
  { value: 3600, label: '1h' },
  { value: 7200, label: '2h' },
  { value: 10800, label: '3h' },
  { value: 21600, label: '6h' },
  { value: 43200, label: '12h' },
  { value: 86400, label: '1d' }
];

/**
 * Returns the smallest step that yields at most 20 data points for the given
 * window. Used as the automatic default when the user changes the time range.
 */
export const getDefaultStep = (windowSecs: number): number => {
  const minStepSecs = windowSecs / 20;
  const match = ALL_STEP_OPTIONS.find(o => o.value >= minStepSecs);
  return match?.value ?? ALL_STEP_OPTIONS[ALL_STEP_OPTIONS.length - 1].value;
};

export const AIStatsHeader: React.FC<{
  heading?: string;
  hideTimeRange?: boolean;
  onWindowChange: (window: number, step: number) => void;
  window: number;
}> = ({ heading, hideTimeRange = false, onWindowChange, window }) => {
  const { i18n, t } = useKialiTranslation();
  // Build when the UI language changes so dropdown option labels stay in sync with the closed label.
  const durationOptions = React.useMemo(
    () =>
      Object.fromEntries(ALL_DURATION_OPTIONS.map(option => [String(option.value), formatLastDuration(option.label)])),
    // eslint-disable-next-line react-hooks/exhaustive-deps, @eslint-react/exhaustive-deps -- language drives translated labels via formatLastDuration
    [i18n.language]
  );
  const selectedDurationLabel = ALL_DURATION_OPTIONS.find(option => option.value === window)?.label ?? String(window);

  return (
    <Grid>
      <GridItem span={hideTimeRange ? 12 : 9}>
        <Title headingLevel={hideTimeRange ? 'h2' : 'h1'} size={TitleSizes['4xl']}>
          {heading ?? t('Consumption of LLM')}
        </Title>
      </GridItem>
      {!hideTimeRange && (
        <GridItem span={3}>
          <Toolbar id="ai-stats-header-toolbar-group">
            <ToolbarContent>
              <ToolbarGroup align={{ default: 'alignEnd' }}>
                <ToolbarItem>
                  <ToolbarDropdown
                    id="ai-stats-duration-dd"
                    handleSelect={value => {
                      const newDuration = Number(value);
                      const newStep = getDefaultStep(newDuration);
                      onWindowChange(newDuration, newStep);
                    }}
                    value={window}
                    label={formatLastDuration(selectedDurationLabel)}
                    options={durationOptions}
                    tooltip={t('Metric time period')}
                  />
                </ToolbarItem>
              </ToolbarGroup>
            </ToolbarContent>
          </Toolbar>
        </GridItem>
      )}
    </Grid>
  );
};
