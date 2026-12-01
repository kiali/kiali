import { render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router';

import { Menu } from '../Menu';

rstest.mock('utils/MeshUtils', () => ({
  isControlPlaneAccessible: () => true
}));

describe('Menu', () => {
  it('renders core nav items without an AI Consumption entry', () => {
    render(
      <MemoryRouter>
        <Menu externalServices={[]} isNavOpen />
      </MemoryRouter>
    );

    expect(screen.getByText('Overview')).toBeInTheDocument();
    expect(screen.queryByText('AI Consumption')).not.toBeInTheDocument();
    expect(screen.queryByText('AI Dashboard')).not.toBeInTheDocument();
  });
});
