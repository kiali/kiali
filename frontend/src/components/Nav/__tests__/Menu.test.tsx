import { render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router';

import { Menu } from '../Menu';

rstest.mock('utils/MeshUtils', () => ({
  isControlPlaneAccessible: () => true
}));

const renderMenu = (aiConsumption: boolean): ReturnType<typeof render> =>
  render(
    <MemoryRouter>
      <Menu aiConsumption={aiConsumption} externalServices={[]} isNavOpen />
    </MemoryRouter>
  );

describe('Menu AI Consumption item', () => {
  it('shows AI Consumption when consumption is enabled and allowed', () => {
    renderMenu(true);

    expect(screen.getByText('AI Consumption')).toBeInTheDocument();
    expect(screen.queryByText('AI Dashboard')).not.toBeInTheDocument();
  });

  it('hides AI Consumption when consumption is not available', () => {
    renderMenu(false);

    expect(screen.queryByText('AI Consumption')).not.toBeInTheDocument();
  });
});
