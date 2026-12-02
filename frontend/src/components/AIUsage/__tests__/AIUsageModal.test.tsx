import { render, screen } from '@testing-library/react';
import { Provider } from 'react-redux';
import { createStore } from 'redux';

import { AIUsageModal } from '../AIUsageModal';

rstest.mock('../AIUsage', () => ({
  AIUsage: () => <div data-test="ai-usage-stub">AI Usage content</div>
}));

const renderModal = (isOpen: boolean): ReturnType<typeof render> => {
  const store = createStore(() => ({
    ai: {
      consumption: { allowed: true, enabled: true },
      enabled: true
    }
  }));

  return render(
    <Provider store={store}>
      <AIUsageModal isOpen={isOpen} onClose={() => {}} />
    </Provider>
  );
};

describe('AIUsageModal', () => {
  it('does not render when closed', () => {
    renderModal(false);

    expect(screen.queryByTestId('ai-usage-modal')).not.toBeInTheDocument();
  });

  it('renders AI Usage title and content when open', () => {
    renderModal(true);

    expect(screen.getByTestId('ai-usage-modal')).toBeInTheDocument();
    expect(screen.getByText('AI Usage')).toBeInTheDocument();
    expect(screen.getByTestId('ai-usage-stub')).toBeInTheDocument();
  });
});
