import type { GlobalAction } from './GlobalActions';
import type { GraphAction } from './GraphActions';
import type { GraphToolbarAction } from './GraphToolbarActions';
import type { HelpDropdownAction } from './HelpDropdownActions';
import type { LoginAction } from './LoginActions';
import type { NotificationCenterAction } from './NotificationCenterActions';
import type { NamespaceAction } from './NamespaceAction';
import type { NamespacesListAction } from './NamespacesListActions';
import type { ServicesListAction } from './ServicesListActions';
import type { AppsListAction } from './AppsListActions';
import type { WorkloadsListAction } from './WorkloadsListActions';
import type { ClusterAction } from './ClusterAction';
import type { UserSettingsAction } from './UserSettingsActions';
import type { TracingAction } from './TracingActions';
import type { MeshTlsAction } from './MeshTlsActions';
import type { TourAction } from './TourActions';
import type { TroubleshootingListAction } from './TroubleshootingListActions';
import type { IstioStatusAction } from './IstioStatusActions';
import type { MetricsStatsAction } from './MetricsStatsActions';
import type { MeshAction } from './MeshActions';
import type { MeshToolbarAction } from './MeshToolbarActions';
import type { ChatAIAction } from './ChatAIActions';

export type KialiAppAction =
  | ChatAIAction
  | ClusterAction
  | GlobalAction
  | GraphAction
  | GraphToolbarAction
  | HelpDropdownAction
  | IstioStatusAction
  | TracingAction
  | LoginAction
  | MeshAction
  | MeshTlsAction
  | MeshToolbarAction
  | NotificationCenterAction
  | MetricsStatsAction
  | NamespaceAction
  | NamespacesListAction
  | ServicesListAction
  | AppsListAction
  | WorkloadsListAction
  | TourAction
  | TroubleshootingListAction
  | UserSettingsAction;
