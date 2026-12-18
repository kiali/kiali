import { render, screen } from '@testing-library/react';
import { HealthStatusPopover } from '../HealthStatusPopover';
import { WorkloadHealth } from 'types/Health';

rstest.mock('utils/I18nUtils', () => ({
  t: (key: string) => key,
  useKialiTranslation: () => ({ t: (key: string) => key })
}));

const mockHealth = (statusName: string, isHealthy: boolean): object => ({
  getStatus: () => ({
    name: statusName,
    id: isHealthy ? 'Healthy' : 'Failure',
    className: isHealthy ? 'icon-healthy' : 'icon-failure',
    color: '#000',
    icon: () => null,
    priority: isHealthy ? 4 : 1,
    status: isHealthy ? 'success' : 'danger'
  })
});

describe('HealthStatusPopover', () => {
  it('renders NA status when health is undefined', (): void => {
    render(<HealthStatusPopover />);
    expect(screen.getByText('n/a')).toBeInTheDocument();
  });

  it('renders status name from healthy health object', (): void => {
    render(<HealthStatusPopover health={mockHealth('Healthy', true) as any} />);
    expect(screen.getByText('Healthy')).toBeInTheDocument();
  });

  it('renders Scaled to 0 for a healthy workload with zero desired replicas', () => {
    const health = WorkloadHealth.fromJson(
      'test',
      'worker',
      {
        status: { status: 'Healthy' },
        workloadStatus: {
          name: 'worker',
          desiredReplicas: 0,
          availableReplicas: 0,
          currentReplicas: 0,
          syncedProxies: -1
        }
      },
      { rateInterval: 60 }
    );

    render(<HealthStatusPopover health={health} />);
    expect(screen.getByText('Scaled to 0')).toBeInTheDocument();
  });

  it('renders status name from unhealthy health object', (): void => {
    render(<HealthStatusPopover health={mockHealth('Failure', false) as any} />);
    expect(screen.getByText('Failure')).toBeInTheDocument();
  });
});
