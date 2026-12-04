import { combineReducers } from 'redux';

import { NotificationCenterReducer } from './NotificationCenter';
import { LoginStateReducer } from './LoginState';
import { HelpDropdownStateReducer } from './HelpDropdownState';
import { GraphDataStateReducer } from './GraphDataState';
import { GlobalStateReducer } from './GlobalState';
import { NamespaceStateReducer } from './NamespaceState';
import { NamespacesListStateReducer } from './NamespacesListState';
import { ServicesListStateReducer } from './ServicesListState';
import { AppsListStateReducer } from './AppsListState';
import { TroubleshootingListStateReducer } from './TroubleshootingListState';
import { WorkloadsListStateReducer } from './WorkloadsListState';
import { ClusterStateReducer } from './ClusterState';
import { UserSettingsStateReducer } from './UserSettingsState';
import { TourStateReducer } from './TourState';
import { MeshTlsStateReducer } from './MeshTlsState';
import { IstioStatusStateReducer } from './IstioStatusState';
import { TracingStateReducer } from './TracingState';
import { MetricsStatsStateReducer } from './MetricsStatsState';
import { MeshDataStateReducer } from './MeshDataState';
import { AiStateReducer } from './ChatAIState';

export const rootReducer = combineReducers({
  ai: AiStateReducer,
  authentication: LoginStateReducer,
  clusters: ClusterStateReducer,
  globalState: GlobalStateReducer,
  graph: GraphDataStateReducer,
  istioStatus: IstioStatusStateReducer,
  mesh: MeshDataStateReducer,
  meshTLSStatus: MeshTlsStateReducer,
  notificationCenter: NotificationCenterReducer,
  metricsStats: MetricsStatsStateReducer,
  namespaces: NamespaceStateReducer,
  namespacesList: NamespacesListStateReducer,
  servicesList: ServicesListStateReducer,
  appsList: AppsListStateReducer,
  workloadsList: WorkloadsListStateReducer,
  statusState: HelpDropdownStateReducer,
  tourState: TourStateReducer,
  tracingState: TracingStateReducer,
  troubleshootingList: TroubleshootingListStateReducer,
  userSettings: UserSettingsStateReducer
});

/* eslint-disable import-x/no-default-export */
export default rootReducer;
