import * as React from 'react';
import { PopoverPosition, Tooltip } from '@patternfly/react-core';
import { HealthDetails } from './HealthDetails';
import * as H from '../../types/Health';
import { createIcon, createTooltipIcon } from '../../config/KialiIcon';
import { healthIndicatorStyle } from '../../styles/HealthStyle';
import { useKialiTranslation } from 'utils/I18nUtils';

interface HealthIndicatorProps {
  health?: H.Health;
  id: string;
  tooltipPlacement?: PopoverPosition;
}

export const HealthIndicator: React.FC<HealthIndicatorProps> = (props: HealthIndicatorProps) => {
  const { t } = useKialiTranslation();
  const globalStatus = props.health ? props.health.getStatus() : H.NA;

  if (props.health) {
    const icon = createIcon(globalStatus);

    return (
      <Tooltip
        aria-label={t('Health indicator')}
        content={
          <div>
            <strong>{H.getHealthStatusLabel(props.health, globalStatus)}</strong>
            <HealthDetails health={props.health} />
          </div>
        }
        position={PopoverPosition.auto}
        className={healthIndicatorStyle}
      >
        {createTooltipIcon(icon)}
      </Tooltip>
    );
  }

  return <span />;
};
