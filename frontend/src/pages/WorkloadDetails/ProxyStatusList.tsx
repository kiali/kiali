import * as React from 'react';
import type { ProxyStatus } from '../../types/Health';
import { isProxyStatusComponentSynced, isProxyStatusSynced } from '../../types/Health';
import { Stack, StackItem } from '@patternfly/react-core';
import { useKialiTranslation } from 'utils/I18nUtils';

type Props = {
  status?: ProxyStatus;
};

export const ProxyStatusList: React.FC<Props> = (props: Props) => {
  const { t } = useKialiTranslation();
  const statusList = (): React.ReactNode[] => {
    if (!props.status) {
      return [];
    }

    return [
      { c: 'CDS', s: props.status.CDS },
      { c: 'EDS', s: props.status.EDS },
      { c: 'LDS', s: props.status.LDS },
      { c: 'RDS', s: props.status.RDS }
    ].map((value: { c: string; s: string }, i: number) => {
      if (!isProxyStatusComponentSynced(value.s)) {
        const status = value.s ? value.s : '-';
        return <StackItem key={`proxy-status-${i}`}>{`${value.c}: ${status}`}</StackItem>;
      } else {
        return null;
      }
    });
  };

  if (props.status && !isProxyStatusSynced(props.status)) {
    return (
      <Stack>
        <StackItem>
          <strong>{t('Istio Proxy Status')}</strong>
        </StackItem>
        {statusList()}
      </Stack>
    );
  } else {
    return null;
  }
};
