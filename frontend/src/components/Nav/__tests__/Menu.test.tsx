import { render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router';

import { serverConfig } from 'config/ServerConfig';
import { Menu } from '../Menu';

let controlPlaneAccessible = true;

rstest.mock('utils/MeshUtils', () => ({
  isControlPlaneAccessible: () => controlPlaneAccessible
}));

const getNavListChildren = (container: HTMLElement): Element[] => {
  return Array.from(container.querySelectorAll('.pf-v6-c-nav__list > *'));
};

describe('Menu', () => {
  const originalTroubleshootingEnabled = serverConfig.troubleshootingEnabled;

  beforeEach(() => {
    controlPlaneAccessible = true;
    serverConfig.troubleshootingEnabled = originalTroubleshootingEnabled;
  });

  afterAll(() => {
    serverConfig.troubleshootingEnabled = originalTroubleshootingEnabled;
  });

  it('renders core nav items without trailing divider when no tracing link exists', () => {
    const { container } = render(
      <MemoryRouter>
        <Menu externalServices={[]} isNavOpen />
      </MemoryRouter>
    );

    expect(screen.getByText('Overview')).toBeInTheDocument();
    expect(screen.getByText('Troubleshooting')).toBeInTheDocument();
    expect(screen.queryByText('Distributed Tracing')).not.toBeInTheDocument();

    const children = getNavListChildren(container);
    const dividers = children.filter(el => el.classList.contains('pf-v6-c-divider'));
    expect(dividers).toHaveLength(1);

    const troubleshootingIdx = children.findIndex(el => el.textContent?.includes('Troubleshooting'));
    const namespacesIdx = children.findIndex(el => el.textContent?.includes('Namespaces'));
    const istioIdx = children.findIndex(el => el.textContent?.includes('Istio Config'));

    expect(children[troubleshootingIdx + 1]).toHaveClass('pf-v6-c-divider');
    expect(namespacesIdx).toBe(troubleshootingIdx + 2);
    expect(istioIdx).toBe(children.length - 1);
  });

  it('keeps separator between Mesh and Namespaces when troubleshooting is disabled', () => {
    serverConfig.troubleshootingEnabled = false;

    const { container } = render(
      <MemoryRouter>
        <Menu externalServices={[]} isNavOpen />
      </MemoryRouter>
    );

    expect(screen.queryByText('Troubleshooting')).not.toBeInTheDocument();

    const children = getNavListChildren(container);
    const dividers = children.filter(el => el.classList.contains('pf-v6-c-divider'));
    expect(dividers).toHaveLength(1);

    const meshIdx = children.findIndex(el => el.textContent?.includes('Mesh'));
    const namespacesIdx = children.findIndex(el => el.textContent?.includes('Namespaces'));
    const istioIdx = children.findIndex(el => el.textContent?.includes('Istio Config'));

    expect(children[meshIdx + 1]).toHaveClass('pf-v6-c-divider');
    expect(namespacesIdx).toBe(meshIdx + 2);
    expect(istioIdx).toBe(children.length - 1);
  });

  it('keeps separator between Traffic Graph and Namespaces when Mesh and Troubleshooting are hidden', () => {
    controlPlaneAccessible = false;
    serverConfig.troubleshootingEnabled = false;

    const { container } = render(
      <MemoryRouter>
        <Menu externalServices={[]} isNavOpen />
      </MemoryRouter>
    );

    expect(screen.queryByText('Mesh')).not.toBeInTheDocument();
    expect(screen.queryByText('Troubleshooting')).not.toBeInTheDocument();

    const children = getNavListChildren(container);
    const dividers = children.filter(el => el.classList.contains('pf-v6-c-divider'));
    expect(dividers).toHaveLength(1);

    const graphIdx = children.findIndex(el => el.textContent?.includes('Traffic Graph'));
    const namespacesIdx = children.findIndex(el => el.textContent?.includes('Namespaces'));

    expect(children[graphIdx + 1]).toHaveClass('pf-v6-c-divider');
    expect(namespacesIdx).toBe(graphIdx + 2);
  });

  it('renders separator after Istio Config when Distributed Tracing link is present', () => {
    serverConfig.troubleshootingEnabled = false;

    const { container } = render(
      <MemoryRouter>
        <Menu externalServices={[{ name: 'jaeger', url: 'https://jaeger.example.com' }]} isNavOpen />
      </MemoryRouter>
    );

    expect(screen.getByText('Distributed Tracing')).toBeInTheDocument();

    const children = getNavListChildren(container);
    const dividers = children.filter(el => el.classList.contains('pf-v6-c-divider'));
    expect(dividers).toHaveLength(2);

    const istioIdx = children.findIndex(el => el.textContent?.includes('Istio Config'));
    const tracingIdx = children.findIndex(el => el.textContent?.includes('Distributed Tracing'));

    expect(children[istioIdx + 1]).toHaveClass('pf-v6-c-divider');
    expect(tracingIdx).toBe(istioIdx + 2);
  });
});
