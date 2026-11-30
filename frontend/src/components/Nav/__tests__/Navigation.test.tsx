import { render, screen } from '@testing-library/react';
import { NavigationComponent } from '../Navigation';
import type { ExternalServiceInfo } from '../../../types/StatusState';
import { MemoryRouter } from 'react-router';
import { store } from 'store/ConfigStore';
import { Provider } from 'react-redux';
import { LoginActions } from 'actions/LoginActions';
import { ColorScheme } from 'types/Common';
import * as HistoryActual from 'app/History' with { rstest: 'importActual' };

rstest.mock('app/History', () => ({
  ...HistoryActual,
  router: {
    state: { location: { pathname: '/overview', search: '', hash: '' } },
    basename: '',
    navigate: rstest.fn()
  }
}));

const session = {
  expiresOn: '2018-05-29 21:51:40.186179601 +0200 CEST m=+36039.431579761',
  username: 'admin'
};

describe('Masthead Navigation', () => {
  beforeEach(() => {
    // we need a user session to render the navigation component
    store.dispatch(LoginActions.loginSuccess(session));
  });

  const externalServicesInfo: ExternalServiceInfo[] = [];

  it('renders Masthead and Sidebar when not in kiosk mode', () => {
    render(
      <Provider store={store}>
        <MemoryRouter>
          <NavigationComponent
            navCollapsed={false}
            setNavCollapsed={() => {}}
            tracingUrl={''}
            externalServices={externalServicesInfo}
            kiosk={''}
            colorScheme={ColorScheme.LIGHT}
            showNotificationCenter={false}
            chatbotEnabled={false}
            aiConsumption={false}
          />
        </MemoryRouter>
      </Provider>
    );
    expect(screen.getByRole('banner')).toBeInTheDocument();
    expect(screen.getByText('Overview')).toBeInTheDocument();
  });

  it('hides Masthead and Sidebar when in kiosk mode', () => {
    render(
      <Provider store={store}>
        <MemoryRouter>
          <NavigationComponent
            navCollapsed={false}
            setNavCollapsed={() => {}}
            tracingUrl={''}
            externalServices={externalServicesInfo}
            kiosk={'true'}
            colorScheme={ColorScheme.LIGHT}
            showNotificationCenter={false}
            chatbotEnabled={false}
            aiConsumption={false}
          />
        </MemoryRouter>
      </Provider>
    );
    expect(screen.queryByRole('banner')).not.toBeInTheDocument();
    expect(screen.queryByText('Overview')).not.toBeInTheDocument();
  });

  it('shows AI Consumption nav item when aiConsumption is enabled', () => {
    render(
      <Provider store={store}>
        <MemoryRouter>
          <NavigationComponent
            navCollapsed={false}
            setNavCollapsed={() => {}}
            tracingUrl={''}
            externalServices={externalServicesInfo}
            kiosk={''}
            colorScheme={ColorScheme.LIGHT}
            showNotificationCenter={false}
            chatbotEnabled={false}
            aiConsumption={true}
          />
        </MemoryRouter>
      </Provider>
    );
    expect(screen.getByText('AI Consumption')).toBeInTheDocument();
    expect(screen.queryByText('AI Dashboard')).not.toBeInTheDocument();
  });

  it('hides AI Consumption nav item when aiConsumption is disabled', () => {
    render(
      <Provider store={store}>
        <MemoryRouter>
          <NavigationComponent
            navCollapsed={false}
            setNavCollapsed={() => {}}
            tracingUrl={''}
            externalServices={externalServicesInfo}
            kiosk={''}
            colorScheme={ColorScheme.LIGHT}
            showNotificationCenter={false}
            chatbotEnabled={false}
            aiConsumption={false}
          />
        </MemoryRouter>
      </Provider>
    );
    expect(screen.queryByText('AI Consumption')).not.toBeInTheDocument();
  });
});
