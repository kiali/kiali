import { Title, TitleSizes } from '@patternfly/react-core';
import * as React from 'react';
import { classes } from 'typestyle';
import { TenantIcon } from '@patternfly/react-icons';
import { kialiStyle } from 'styles/StyleUtils';
import { PFSpacer } from 'styles/PfSpacer';
import { flexFillStyle, noShrinkStyle } from 'styles/FlexStyles';
import { useSelector } from 'react-redux';
import type { KialiAppState } from 'store/Store';
import { t } from 'utils/I18nUtils';
import { AIConsumption } from './AIConsumption/AIConsumption';
import { Navigate } from 'react-router';
import { Paths } from 'config';

const pageContentStyle = kialiStyle({
  flex: 1,
  minHeight: 0,
  overflowY: 'auto',
  padding: PFSpacer.md
});

const pageTitleStyle = kialiStyle({
  alignItems: 'center',
  display: 'flex',
  flexShrink: 0,
  gap: PFSpacer.sm,
  marginBottom: PFSpacer.md,
  paddingLeft: PFSpacer.md,
  paddingRight: PFSpacer.md,
  paddingTop: PFSpacer.md
});

/** Metrics on (consumption.enabled) and user may open the cluster consumption view (consumption.allowed). */
export const showAIConsumption = (aiConfig: KialiAppState['ai']): boolean => {
  return !!(aiConfig.consumption?.enabled && aiConfig.consumption.allowed);
};

export const AIDashboardPage: React.FC = () => {
  const aiConfig = useSelector((state: KialiAppState) => state.ai);

  if (!showAIConsumption(aiConfig)) {
    return <Navigate to={`/${Paths.OVERVIEW}`} replace />;
  }

  return (
    <div className={flexFillStyle}>
      <Title
        className={classes(pageTitleStyle, noShrinkStyle)}
        data-test="ai-consumption-title"
        headingLevel="h1"
        size={TitleSizes['2xl']}
      >
        <TenantIcon /> {t('AI Consumption')}
      </Title>
      <div className={pageContentStyle}>
        <AIConsumption />
      </div>
    </div>
  );
};
