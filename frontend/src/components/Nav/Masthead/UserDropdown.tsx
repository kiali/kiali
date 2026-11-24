import * as React from 'react';
import { SessionTimeout } from '../../SessionTimeout/SessionTimeout';
import { config, isMultiCluster } from '../../../config';
import { MILLISECONDS } from '../../../types/Common';
import type { KialiAppState, LoginSession } from '../../../store/Store';
import { authenticationConfig } from '../../../config/AuthenticationConfig';
import { AuthStrategy } from '../../../types/Auth';
import { diffMs, isSameOrBefore } from 'utils/DateTimeUtils';
import type { KialiDispatch } from 'types/Redux';
import { LoginThunkActions } from '../../../actions/LoginThunkActions';
import { connect } from 'react-redux';
import * as API from '../../../services/Api';
import { kialiStyle } from 'styles/StyleUtils';
import { namespacesPerClusterSelector } from 'store/Selectors';
import { PreferencesModal } from './PreferencesModal';
import { AIUsageModal } from 'components/AIUsage';
import { isParentOwnedAppearance } from 'utils/AppearanceUtils';
import { Divider, Dropdown, DropdownGroup, DropdownItem, DropdownList, MenuToggle } from '@patternfly/react-core';
import type { MenuToggleElement } from '@patternfly/react-core';
import { t } from 'utils/I18nUtils';
import { GlobalActions } from 'actions/GlobalActions';

type ReduxStateProps = {
  aiEnabled: boolean;
  clusters?: string[];
  isPreferencesOpen: boolean;
  session?: LoginSession;
};

type ReduxDispatchProps = {
  closePreferences: () => void;
  extendSession: (session: LoginSession) => void;
  logout: () => void;
  openPreferences: () => void;
};

type UserProps = ReduxStateProps & ReduxDispatchProps;

type UserState = {
  checkSessionTimerId?: ReturnType<typeof setInterval>;
  isAIUsageOpen: boolean;
  isDropdownOpen: boolean;
  isSessionTimeoutDismissed: boolean;
  showSessionTimeOut: boolean;
  timeCountDownSeconds: number;
  timeLeftTimerId?: ReturnType<typeof setInterval>;
};

const dropdownStyle = kialiStyle({
  marginRight: '0.5rem'
});

class UserDropdownComponent extends React.Component<UserProps, UserState> {
  constructor(props: UserProps) {
    super(props);

    this.state = {
      showSessionTimeOut: false,
      timeCountDownSeconds: this.timeLeft() / MILLISECONDS,
      isSessionTimeoutDismissed: false,
      isAIUsageOpen: false,
      isDropdownOpen: false
    };
  }

  componentDidMount(): void {
    const checkSessionTimerId = setInterval(() => {
      this.checkSession();
    }, 3000);

    const timeLeftTimerId = setInterval(() => {
      this.setState({ timeCountDownSeconds: this.timeLeft() / MILLISECONDS });
    }, 1000);

    this.setState({
      checkSessionTimerId: checkSessionTimerId,
      timeLeftTimerId: timeLeftTimerId
    });
  }

  componentWillUnmount(): void {
    if (this.state.checkSessionTimerId) {
      clearInterval(this.state.checkSessionTimerId);
    }

    if (this.state.timeLeftTimerId) {
      clearInterval(this.state.timeLeftTimerId);
    }
  }

  timeLeft = (): number => {
    const expiresOn = new Date(this.props.session!.expiresOn);
    const now = new Date();

    if (isSameOrBefore(expiresOn, now)) {
      this.props.logout();
    }

    return diffMs(expiresOn, now);
  };

  checkSession = (): void => {
    if (this.timeLeft() < config.session.timeOutforWarningUser) {
      this.setState({ showSessionTimeOut: true });
    }
  };

  handleLogout = (): void => {
    if (authenticationConfig.logoutEndpoint) {
      API.logout()
        .then(_ => {
          (document.getElementById('openshiftlogout') as HTMLFormElement).submit();
        })
        .catch(error => {
          const errorMsg = error.response && error.response.data.error ? error.response.data.error : error.message;
          console.error(`Logout failed. "kiali-token" cookie may need to be cleared manually: ${errorMsg}`);
          (document.getElementById('openshiftlogout') as HTMLFormElement).submit();
        });
    } else {
      this.props.logout();
    }
  };

  extendSession = (session: LoginSession): void => {
    this.props.extendSession(session);
    this.setState({ showSessionTimeOut: false });
  };

  onDropdownToggle = (isDropdownOpen: boolean): void => {
    this.setState({
      isDropdownOpen
    });
  };

  onDropdownSelect = (): void => {
    this.setState({
      isDropdownOpen: !this.state.isDropdownOpen
    });
  };

  openAIUsage = (): void => {
    this.setState({
      isDropdownOpen: false,
      isAIUsageOpen: true
    });
  };

  closeAIUsage = (): void => {
    this.setState({
      isAIUsageOpen: false
    });
  };

  openPreferences = (): void => {
    this.setState({ isDropdownOpen: false });
    this.props.openPreferences();
  };

  render(): React.ReactNode {
    const { isAIUsageOpen, isDropdownOpen } = this.state;
    const { isPreferencesOpen } = this.props;
    const showAIUsage = this.props.aiEnabled;
    const showPreferences = !isParentOwnedAppearance();

    const clusterIsInSessionInfo = (cluster: string): boolean =>
      this.props.session?.clusterInfo?.[cluster] !== undefined;

    const canLogout =
      authenticationConfig.strategy !== AuthStrategy.anonymous && authenticationConfig.strategy !== AuthStrategy.header;

    // We want to show a dropdown per cluster the user is not logged into yet.
    // The clusters you are logged into are in session.clusterInfo and all
    // the clusters are in authenticationConfig.authorizationEndpointPerCluster.
    // So the clusters you are not logged into is authenticationConfig.authorizationEndpointPerCluster - session.clusterInfo.
    // Two groups of clusters: those you are logged into and those you are not.
    const loggedInClusters: { cluster: string; endpoint: string }[] = [];
    const loggedOutClusters: { cluster: string; endpoint: string }[] = [];
    if (authenticationConfig.authorizationEndpointPerCluster !== undefined) {
      Object.entries(authenticationConfig.authorizationEndpointPerCluster).forEach(([cluster, endpoint]) => {
        clusterIsInSessionInfo(cluster)
          ? loggedInClusters.push({ cluster: cluster, endpoint: endpoint })
          : loggedOutClusters.push({ cluster: cluster, endpoint: endpoint });
      });
    }
    const hasDropdownActions =
      showAIUsage || showPreferences || canLogout || loggedInClusters.length > 0 || loggedOutClusters.length > 0;

    return (
      <>
        <SessionTimeout
          onLogout={this.props.logout}
          onExtendSession={this.extendSession}
          onDismiss={this.dismissHandler}
          show={this.state.showSessionTimeOut && !this.state.isSessionTimeoutDismissed}
          timeOutCountDown={this.state.timeCountDownSeconds}
        />

        {this.props.session && !hasDropdownActions && (
          <span className={dropdownStyle}>{this.props.session.username}</span>
        )}

        {this.props.session && hasDropdownActions && (
          <Dropdown
            toggle={(toggleRef: React.Ref<MenuToggleElement>) => (
              <MenuToggle
                ref={toggleRef}
                onClick={() => this.onDropdownToggle(!isDropdownOpen)}
                className={dropdownStyle}
                isExpanded={isDropdownOpen}
                variant="plainText"
              >
                {this.props.session?.username}
              </MenuToggle>
            )}
            isOpen={isDropdownOpen}
            onSelect={this.onDropdownSelect}
            popperProps={{ position: 'right' }}
            onOpenChange={(isOpen: boolean) => this.onDropdownToggle(isOpen)}
          >
            {isMultiCluster && loggedInClusters.length > 0 && (
              <>
                <DropdownGroup label={t('logged-in clusters')} labelHeadingLevel="h3">
                  <DropdownList>
                    {loggedInClusters.map(clusterInfo => {
                      return (
                        <DropdownItem isDisabled={true} key={clusterInfo.cluster}>
                          {clusterInfo.cluster}
                        </DropdownItem>
                      );
                    })}
                  </DropdownList>
                </DropdownGroup>
                <Divider component="li" />
              </>
            )}

            {isMultiCluster && loggedOutClusters.length > 0 && (
              <>
                <DropdownGroup label={t('logged-out clusters')} labelHeadingLevel="h3">
                  <DropdownList>
                    {loggedOutClusters.map(clusterInfo => {
                      return (
                        <DropdownItem key={clusterInfo.cluster} to={clusterInfo.endpoint}>
                          {t('Login to {{cluster}}', { cluster: clusterInfo.cluster })}
                        </DropdownItem>
                      );
                    })}
                  </DropdownList>
                </DropdownGroup>
                <Divider component="li" />
              </>
            )}

            {showAIUsage && (
              <DropdownItem data-test="ai-usage" key={'ai_usage_option'} onClick={this.openAIUsage}>
                {t('AI Usage')}
              </DropdownItem>
            )}
            {showPreferences && (
              <DropdownItem data-test="preferences" key={'preferences_option'} onClick={this.openPreferences}>
                {t('Preferences')}
              </DropdownItem>
            )}
            {(showAIUsage || showPreferences) && canLogout && <Divider component="li" />}
            {canLogout && (
              <DropdownItem data-test="user-logout" key={'user_logout_option'} onClick={this.handleLogout}>
                {t('Logout')}
              </DropdownItem>
            )}
          </Dropdown>
        )}

        <AIUsageModal isOpen={isAIUsageOpen} onClose={this.closeAIUsage} />
        <PreferencesModal isOpen={isPreferencesOpen} onClose={this.props.closePreferences} />

        {authenticationConfig.strategy === AuthStrategy.openshift && authenticationConfig.logoutEndpoint && (
          <form id="openshiftlogout" action={authenticationConfig.logoutEndpoint} method="post">
            <input type="hidden" name="then" value={authenticationConfig.logoutRedirect} />
          </form>
        )}
      </>
    );
  }

  private dismissHandler = (): void => {
    this.setState({ isSessionTimeoutDismissed: true });
  };
}

const mapStateToProps = (state: KialiAppState): ReduxStateProps => ({
  aiEnabled: state.ai.enabled,
  clusters: Array.from(namespacesPerClusterSelector(state).keys()),
  isPreferencesOpen: state.globalState.preferencesOpen,
  session: state.authentication.session
});

const mapDispatchToProps = (dispatch: KialiDispatch): ReduxDispatchProps => ({
  closePreferences: () => dispatch(GlobalActions.setPreferencesOpen(false)),
  logout: () => dispatch(LoginThunkActions.logout()),
  extendSession: (session: LoginSession) => dispatch(LoginThunkActions.extendSession(session)),
  openPreferences: () => dispatch(GlobalActions.setPreferencesOpen(true))
});

export const UserDropdown = connect(mapStateToProps, mapDispatchToProps)(UserDropdownComponent);
