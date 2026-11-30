import { render, screen } from '@testing-library/react';
import { Provider } from 'react-redux';
import { createStore } from 'redux';
import { MemoryRouter, Route, Routes } from 'react-router';

import { AIDashboardPage, showAIConsumption } from '../AIDashboardPage';

rstest.mock('../AIConsumption/AIConsumption', () => ({
  AIConsumption: () => <div data-test="ai-consumption-stub">AI Consumption content</div>
}));

const renderPage = (consumption: { allowed: boolean; enabled: boolean }): ReturnType<typeof render> => {
  const store = createStore(() => ({
    ai: {
      chat: { allowed: true, enabled: true },
      consumption,
      enabled: true
    }
  }));

  return render(
    <Provider store={store}>
      <MemoryRouter initialEntries={['/ai']}>
        <Routes>
          <Route path="/ai" element={<AIDashboardPage />} />
          <Route path="/overview" element={<div data-test="overview-page">Overview</div>} />
        </Routes>
      </MemoryRouter>
    </Provider>
  );
};

describe('showAIConsumption', () => {
  it('is true only when consumption is enabled and allowed', () => {
    expect(showAIConsumption({ consumption: { allowed: true, enabled: true } } as any)).toBe(true);
    expect(showAIConsumption({ consumption: { allowed: false, enabled: true } } as any)).toBe(false);
    expect(showAIConsumption({ consumption: { allowed: true, enabled: false } } as any)).toBe(false);
    expect(showAIConsumption({ consumption: { allowed: false, enabled: false } } as any)).toBe(false);
  });
});

describe('AIDashboardPage', () => {
  it('renders AI Consumption title and content when allowed', () => {
    renderPage({ allowed: true, enabled: true });

    expect(screen.getByTestId('ai-consumption-title')).toHaveTextContent('AI Consumption');
    expect(screen.getByTestId('ai-consumption-stub')).toBeInTheDocument();
    expect(screen.queryByText('AI User Usage')).not.toBeInTheDocument();
    expect(screen.queryByText('AI Dashboard')).not.toBeInTheDocument();
  });

  it('redirects to overview when consumption is not enabled and allowed', () => {
    renderPage({ allowed: false, enabled: true });

    expect(screen.getByTestId('overview-page')).toBeInTheDocument();
    expect(screen.queryByTestId('ai-consumption-title')).not.toBeInTheDocument();
  });
});
