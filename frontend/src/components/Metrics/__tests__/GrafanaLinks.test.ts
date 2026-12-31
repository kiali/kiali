import { GrafanaLinks } from '../GrafanaLinks';
import { buildPersesLinks } from '../PersesLinks';
import { ISTIO_WORKLOAD_DASHBOARD } from 'types/GrafanaInfo';
import { MetricsObjectTypes } from 'types/Metrics';

const openshiftWorkloadBase =
  'https://console.example.com/monitoring/v2/dashboards/view?dashboard=istio-workload-dashboard&project=sail-operator&refresh=0s';

describe('Grafana links', () => {
  it('build service links', () => {
    const links = GrafanaLinks.buildGrafanaLinks({
      links: [
        {
          name: 'View in Grafana',
          url: 'http://grafana:3000',
          variables: { namespace: 'var-namespace', service: 'var-service', datasource: 'var-datasource' }
        },
        {
          name: 'View in Grafana 2',
          url: 'http://grafana:3000?orgId=1',
          variables: { namespace: 'var-namespace', service: 'var-service', datasource: 'var-datasource' }
        }
      ],
      namespace: 'my-namespace',
      object: 'my-service',
      objectType: MetricsObjectTypes.SERVICE
    });
    expect(links).toHaveLength(2);
    expect(links[0][0]).toEqual('View in Grafana');
    expect(links[0][1]).toEqual(
      'http://grafana:3000?var-service=my-service.my-namespace.svc.cluster.local&var-namespace=my-namespace'
    );
    expect(links[1][0]).toEqual('View in Grafana 2');
    expect(links[1][1]).toEqual(
      'http://grafana:3000?orgId=1&var-service=my-service.my-namespace.svc.cluster.local&var-namespace=my-namespace'
    );
  });

  it('build workload links', () => {
    const links = GrafanaLinks.buildGrafanaLinks({
      links: [
        {
          name: 'View in Grafana',
          url: 'http://grafana:3000',
          variables: { namespace: 'var-namespace', workload: 'var-workload', datasource: 'var-datasource' }
        },
        {
          name: 'View in Grafana 2',
          url: 'http://grafana:3000?orgId=1',
          variables: { namespace: 'var-namespace', workload: 'var-workload' }
        }
      ],
      namespace: 'my-namespace',
      object: 'my-workload',
      datasourceUID: 'PROMETHEUSUID',
      objectType: MetricsObjectTypes.WORKLOAD
    });
    expect(links).toHaveLength(2);
    expect(links[0][0]).toEqual('View in Grafana');
    expect(links[0][1]).toEqual(
      'http://grafana:3000?var-workload=my-workload&var-namespace=my-namespace&var-datasource=PROMETHEUSUID'
    );
    expect(links[1][0]).toEqual('View in Grafana 2');
    expect(links[1][1]).toEqual('http://grafana:3000?orgId=1&var-workload=my-workload&var-namespace=my-namespace');
  });

  it('build app links', () => {
    const links = GrafanaLinks.buildGrafanaLinks({
      links: [
        {
          name: 'View in Grafana',
          url: 'http://grafana:3000',
          variables: {
            namespace: 'var-namespace',
            app: 'var-app',
            version: 'var-version',
            datasource: 'var-datasource'
          }
        },
        {
          name: 'View in Grafana 2',
          url: 'http://grafana:3000?orgId=1',
          variables: { namespace: 'var-namespace', app: 'var-app' }
        }
      ],
      namespace: 'my-namespace',
      object: 'my-app',
      objectType: MetricsObjectTypes.APP,
      version: 'v1'
    });
    expect(links).toHaveLength(2);
    expect(links[0][0]).toEqual('View in Grafana');
    expect(links[0][1]).toEqual('http://grafana:3000?var-app=my-app&var-namespace=my-namespace&var-version=v1');
    expect(links[1][0]).toEqual('View in Grafana 2');
    expect(links[1][1]).toEqual('http://grafana:3000?orgId=1&var-app=my-app&var-namespace=my-namespace');
  });
});

describe('Perses links', () => {
  it('builds OpenShift-format workload links with namespace and datasource', () => {
    const links = buildPersesLinks({
      links: [
        {
          name: ISTIO_WORKLOAD_DASHBOARD,
          url: openshiftWorkloadBase,
          variables: {
            datasource: 'var-datasource',
            namespace: 'var-namespace',
            workload: 'var-workload'
          }
        }
      ],
      namespace: 'bookinfo',
      object: 'details-v1',
      objectType: MetricsObjectTypes.WORKLOAD,
      project: 'istio'
    });

    expect(links).toHaveLength(1);
    expect(links[0][0]).toEqual(ISTIO_WORKLOAD_DASHBOARD);
    expect(links[0][1]).toContain('var-workload=details-v1');
    expect(links[0][1]).toContain('var-namespace=bookinfo');
    expect(links[0][1]).toContain('var-datasource=istio');
    expect(links[0][1]).toMatch(
      /^https:\/\/console\.example\.com\/monitoring\/v2\/dashboards\/view\?dashboard=istio-workload-dashboard/
    );
  });

  it('builds upstream Perses workload links', () => {
    const links = buildPersesLinks({
      links: [
        {
          name: ISTIO_WORKLOAD_DASHBOARD,
          url: 'http://localhost:4000/projects/istio/dashboards/istio-workload-dashboard',
          variables: {
            datasource: 'var-datasource',
            namespace: 'var-namespace',
            workload: 'var-workload'
          }
        }
      ],
      namespace: 'bookinfo',
      object: 'details-v1',
      objectType: MetricsObjectTypes.WORKLOAD,
      project: 'istio'
    });

    expect(links).toHaveLength(1);
    expect(links[0][1]).toEqual(
      'http://localhost:4000/projects/istio/dashboards/istio-workload-dashboard?var-workload=details-v1&var-namespace=bookinfo&var-datasource=istio'
    );
  });

  it('builds OpenShift-format service links', () => {
    const links = buildPersesLinks({
      links: [
        {
          name: 'Istio Service Dashboard',
          url: 'https://console.example.com/monitoring/v2/dashboards/view?dashboard=istio-service-dashboard&project=sail-operator&refresh=0s',
          variables: {
            namespace: 'var-namespace',
            service: 'var-service'
          }
        }
      ],
      namespace: 'bookinfo',
      object: 'productpage',
      objectType: MetricsObjectTypes.SERVICE
    });

    expect(links).toHaveLength(1);
    expect(links[0][1]).toContain('var-service=productpage.bookinfo.svc.cluster.local');
    expect(links[0][1]).toContain('var-namespace=bookinfo');
  });

  it('omits links when required object variables are not configured', () => {
    const links = buildPersesLinks({
      links: [
        {
          name: ISTIO_WORKLOAD_DASHBOARD,
          url: openshiftWorkloadBase,
          variables: { namespace: 'var-namespace' }
        }
      ],
      namespace: 'bookinfo',
      object: 'details-v1',
      objectType: MetricsObjectTypes.WORKLOAD
    });

    expect(links).toHaveLength(0);
  });
});
