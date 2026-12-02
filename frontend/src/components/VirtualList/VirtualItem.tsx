import * as React from 'react';
import { Tr } from '@patternfly/react-table';
import type { Resource, RenderResource } from './Config';
import { hasHealth, GVKToBadge } from './Config';
import type { PFBadgeType } from '../Pf/PfBadges';
import { PromisesRegistry } from '../../utils/CancelablePromises';
import type { Health } from '../../types/Health';
import type { StatefulFiltersRef } from '../Filters/StatefulFilters';
import { actionRenderer } from './Renderers';
import { getGVKTypeString, getIstioObjectGVK, kindToStringIncludeK8s } from '../../utils/IstioConfigUtils';

export const getVirtualItemKey = (item: RenderResource): string => {
  if ('rowKey' in item) {
    return item.rowKey;
  }

  const cluster = item.cluster ? `_Cluster${item.cluster}` : '';
  const namespace = 'namespace' in item ? `_Ns${item.namespace}` : '';
  const type =
    'type' in item
      ? `_${item.type}`
      : 'kind' in item && 'apiVersion' in item
        ? `_${kindToStringIncludeK8s(item.apiVersion, item.kind)}`
        : 'gvk' in item
          ? `_${item.gvk.Kind}`
          : '';
  // End result looks like: VirtualItem_Clusterwest_Nsbookinfo_networking.istio.io.v1.Gateway_bookinfo-gateway

  return `VirtualItem${cluster}${namespace}${type}_${item.name}`;
};

type VirtualItemProps = {
  action?: JSX.Element;
  className?: string;
  columns: any[];
  config: Resource;
  index: number;
  item: RenderResource;
  statefulFilterProps?: StatefulFiltersRef;
  style?: React.CSSProperties;
};

type VirtualItemState = {
  health?: Health;
};

export class VirtualItem extends React.Component<VirtualItemProps, VirtualItemState> {
  private promises = new PromisesRegistry();

  constructor(props: VirtualItemProps) {
    super(props);
    this.state = { health: undefined };
  }

  componentDidMount(): void {
    if (hasHealth(this.props.item)) {
      this.setState({ health: this.props.item.health });
    }
  }

  componentDidUpdate(prevProps: VirtualItemProps): void {
    if (hasHealth(this.props.item) && this.props.item.health !== prevProps.item['health']) {
      this.setState({ health: this.props.item.health });
    }
  }

  componentWillUnmount(): void {
    this.promises.cancelAll();
  }

  renderDetails = (item: RenderResource, health?: Health): React.ReactNode => {
    return this.props.columns
      .filter(object => !!object.renderer)
      .map(object => object.renderer(item, this.props.config, this.getBadge(), health, this.props.statefulFilterProps));
  };

  getBadge = (): PFBadgeType | undefined => {
    // TODO this.props.item.type
    return this.props.config.name !== 'istio'
      ? this.props.config.badge
      : GVKToBadge[getGVKTypeString(getIstioObjectGVK(this.props.item['apiVersion'], this.props.item['kind']))];
  };

  render(): React.ReactNode {
    const { style, className, item } = this.props;
    const key = getVirtualItemKey(item);

    return (
      <Tr style={style} className={className} role="row" key={key} data-test={key}>
        {this.renderDetails(item, this.state.health)}
        {this.props.action && actionRenderer(key, this.props.action)}
      </Tr>
    );
  }
}
