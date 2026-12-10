import * as React from 'react';
import { KialiLink } from 'components/Link/KialiLink';

type TroubleshootingLinkProps = {
  children: React.ReactNode;
  dataTest?: string;
  to: string;
};

/**
 * Resource links on the troubleshooting page.
 * Uses KialiLink so OSSMC parent kiosk mode receives Kiali paths and rewrites them
 * with plugin `resolveConsoleUrl` (same as other in-app links).
 */
export const TroubleshootingLink: React.FC<TroubleshootingLinkProps> = ({ children, dataTest, to }) => (
  <KialiLink dataTest={dataTest} to={to}>
    {children}
  </KialiLink>
);
