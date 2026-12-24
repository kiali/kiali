import * as React from 'react';
import { ToolbarItem } from '@patternfly/react-core';
import { ExternalLinkAltIcon } from '@patternfly/react-icons';

import { MetricsObjectTypes } from 'types/Metrics';
import type { ExternalLink } from 'types/Dashboards';
import { ISTIO_ZTUNNEL_DASHBOARD } from 'types/Dashboards';

type Props = {
  links: ExternalLink[];
  namespace: string;
  object: string;
  objectType: MetricsObjectTypes;
  project?: string;
  version?: string;
};

const buildObjectPersesUrl = (baseUrl: string, link: ExternalLink, props: Props): string | undefined => {
  const first = baseUrl.includes('?') ? '&' : '?';
  const nsvar = link.variables.namespace ? `&${link.variables.namespace}=${props.namespace}` : '';
  const dsvar = link.variables.datasource && props.project ? `&${link.variables.datasource}=${props.project}` : '';
  const vervar = link.variables.version && props.version ? `&${link.variables.version}=${props.version}` : '';

  switch (props.objectType) {
    case MetricsObjectTypes.SERVICE: {
      if (link.variables.service) {
        const fullServiceName = `${props.object}.${props.namespace}.svc.cluster.local`;
        return `${baseUrl}${first}${link.variables.service}=${fullServiceName}${nsvar}${dsvar}${vervar}`;
      }
      break;
    }
    case MetricsObjectTypes.WORKLOAD:
      if (link.variables.workload) {
        return `${baseUrl}${first}${link.variables.workload}=${props.object}${nsvar}${dsvar}${vervar}`;
      }
      break;
    case MetricsObjectTypes.APP:
      if (link.variables.app) {
        return `${baseUrl}${first}${link.variables.app}=${props.object}${nsvar}${dsvar}${vervar}`;
      }
      break;
    default:
      break;
  }

  return undefined;
};

export const buildPersesLinks = (props: Props): [string, string][] => {
  const links: [string, string][] = [];
  props.links.forEach(d => {
    try {
      const parsed = new URL(d.url);
      if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
        return;
      }
    } catch {
      return;
    }
    if (MetricsObjectTypes.ZTUNNEL !== props.objectType || d.name !== ISTIO_ZTUNNEL_DASHBOARD) {
      const builtUrl = buildObjectPersesUrl(d.url, d, props);
      if (builtUrl) {
        links.push([d.name, builtUrl]);
      }
    } else {
      if (MetricsObjectTypes.ZTUNNEL === props.objectType && d.name === ISTIO_ZTUNNEL_DASHBOARD) {
        links.push([d.name, d.url]);
      }
    }
  });
  return links;
};

export const PersesLinks: React.FC<Props> = props => {
  const links = buildPersesLinks(props);

  return (
    <>
      {links.length === 1 && (
        <ToolbarItem style={{ borderRight: 'none' }}>
          <a id={'perses_link_0'} title={links[0][0]} href={links[0][1]} target="_blank" rel="noopener noreferrer">
            View in Perses <ExternalLinkAltIcon />
          </a>
        </ToolbarItem>
      )}
      {links.length > 1 && (
        <ToolbarItem style={{ borderRight: 'none' }}>
          View in Perses:&nbsp;
          {links
            .map((link, idx) => (
              <a
                key={link[1]}
                id={`perses_link_${idx}`}
                title={link[0]}
                href={link[1]}
                target="_blank"
                rel="noopener noreferrer"
              >
                {link[0]} <ExternalLinkAltIcon />
              </a>
            ))
            .reduce((prev, curr) => [prev, ', ', curr] as any)}
        </ToolbarItem>
      )}
    </>
  );
};
