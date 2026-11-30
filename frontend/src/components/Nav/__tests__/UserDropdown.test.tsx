import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { Provider } from 'react-redux';
import { MemoryRouter } from 'react-router';

import { LoginActions } from 'actions/LoginActions';
import { store } from 'store/ConfigStore';
import { ChatAIActions } from 'actions/ChatAIActions';
import type { AIConfig } from 'types/Chatbot';
import { UserDropdown } from '../Masthead/UserDropdown';

rstest.mock('components/AIUsage', () => ({
  AIUsageModal: ({ isOpen }: { isOpen: boolean }) =>
    isOpen ? <div data-test="ai-usage-modal">AI Usage modal</div> : null
}));

const session = {
  expiresOn: '2099-05-29 21:51:40.186179601 +0200 CEST m=+36039.431579761',
  username: 'admin'
};

const setAI = (overrides: Partial<AIConfig> & { enabled: boolean }): void => {
  store.dispatch(
    ChatAIActions.setAI({
      chat: {
        allowed: false,
        defaultProvider: '',
        enabled: false,
        providers: [],
        store: { enabled: false },
        ...(overrides.chat ?? {})
      },
      consumption: {
        allowed: false,
        enabled: false,
        ...(overrides.consumption ?? {})
      },
      enabled: overrides.enabled
    })
  );
};

const openUserMenu = async (): Promise<void> => {
  render(
    <Provider store={store}>
      <MemoryRouter>
        <UserDropdown />
      </MemoryRouter>
    </Provider>
  );
  await userEvent.click(screen.getByText('admin'));
};

describe('UserDropdown AI Usage', () => {
  beforeEach(() => {
    store.dispatch(LoginActions.loginSuccess(session));
  });

  it('shows AI Usage above Preferences when ai.enabled is true', async () => {
    setAI({ enabled: true });

    await openUserMenu();

    const aiUsage = screen.getByTestId('ai-usage');
    const preferences = screen.getByTestId('preferences');
    expect(aiUsage).toHaveTextContent('AI Usage');
    expect(aiUsage.compareDocumentPosition(preferences) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it('opens the AI Usage modal from the menu item when ai.enabled is true', async () => {
    setAI({ enabled: true });

    await openUserMenu();
    await userEvent.click(screen.getByRole('menuitem', { name: 'AI Usage' }));

    expect(await screen.findByTestId('ai-usage-modal')).toBeInTheDocument();
  });

  it('hides AI Usage when ai.enabled is false', async () => {
    setAI({ enabled: false });

    await openUserMenu();

    expect(screen.queryByTestId('ai-usage')).not.toBeInTheDocument();
    expect(screen.getByTestId('preferences')).toBeInTheDocument();
  });

  it('hides AI Usage when ai.enabled is false even if chat and consumption are enabled', async () => {
    setAI({
      chat: { allowed: true, defaultProvider: '', enabled: true, providers: [], store: { enabled: false } },
      consumption: { allowed: true, enabled: true },
      enabled: false
    });

    await openUserMenu();

    expect(screen.queryByTestId('ai-usage')).not.toBeInTheDocument();
  });

  it('shows AI Usage when ai.enabled is true even if chat and consumption are disabled', async () => {
    setAI({
      chat: { allowed: false, defaultProvider: '', enabled: false, providers: [], store: { enabled: false } },
      consumption: { allowed: false, enabled: false },
      enabled: true
    });

    await openUserMenu();

    expect(screen.getByTestId('ai-usage')).toBeInTheDocument();
  });
});
