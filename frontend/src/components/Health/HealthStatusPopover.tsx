import * as React from 'react';
import { Popover, PopoverPosition } from '@patternfly/react-core';
import { createIcon } from '../../config/KialiIcon';
import * as H from '../../types/Health';
import { NA, HEALTHY } from '../../types/Health';
import { HealthDetails } from './HealthDetails';
import { useKialiTranslation } from 'utils/I18nUtils';
import { inlineIconRowStyle } from 'styles/FlexStyles';

type HealthStatusPopoverProps = {
  health?: H.Health;
};

export const HealthStatusPopover: React.FC<HealthStatusPopoverProps> = ({ health }) => {
  const { t } = useKialiTranslation();
  const status = health ? health.getStatus() : NA;
  const statusLabel = health ? H.getHealthStatusLabel(health, status) : status.name;
  const isUnhealthy = health && status !== HEALTHY && status !== NA;

  const statusContent = (
    <span className={inlineIconRowStyle} style={isUnhealthy ? { cursor: 'pointer' } : undefined}>
      {createIcon(status)}
      {statusLabel}
    </span>
  );

  if (health && isUnhealthy) {
    return (
      <Popover
        aria-label={t('Health details')}
        position={PopoverPosition.right}
        triggerAction="click"
        showClose={true}
        headerContent={
          <span className={inlineIconRowStyle}>
            {createIcon(status)} <strong>{statusLabel}</strong>
          </span>
        }
        bodyContent={<HealthDetails health={health} />}
      >
        {statusContent}
      </Popover>
    );
  }

  return statusContent;
};
