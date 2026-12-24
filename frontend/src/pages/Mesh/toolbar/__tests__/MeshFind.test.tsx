import * as React from 'react';
import { render } from '@testing-library/react';
import { Provider } from 'react-redux';
import { store } from 'store/ConfigStore';
import { MeshFindComponent } from '../MeshFind';
import { MeshLayout } from 'pages/Mesh/layouts/LayoutFactory';

const Wrapper: React.FC<{ children: React.ReactNode }> = ({ children }) => (
  <Provider store={store}>{children}</Provider>
);

const testSetter = (_val: string): undefined => undefined;
const layout = MeshLayout.Dagre;

describe('Parse find value test', () => {
  it('should return the correct selector for raw find values', () => {
    const ref = React.createRef<MeshFindComponent>();
    render(
      <MeshFindComponent
        ref={ref}
        controller={undefined}
        updateTime={0}
        findValue="testFind"
        hideValue="testHide"
        layout={layout}
        setFindValue={testSetter}
        setHideValue={testSetter}
      />,
      { wrapper: Wrapper }
    );

    const instance = ref.current;
    if (!instance) {
      throw new Error('MeshFind did not mount');
    }

    const parseValue = (value: string): unknown => instance['parseValue'](value, true);

    // check coverage of node operands
    expect(parseValue('namespace = foo')).toEqual({
      edgeSelector: [],
      nodeSelector: [[{ op: '=', prop: 'namespace', val: 'foo' }]]
    });
    expect(parseValue('ns = foo')).toEqual({
      edgeSelector: [],
      nodeSelector: [[{ op: '=', prop: 'namespace', val: 'foo' }]]
    });

    // check coverage of edge operands

    // check all numeric operators

    // check all string operators
    expect(parseValue('namespace = foo')).toEqual({
      edgeSelector: [],
      nodeSelector: [[{ op: '=', prop: 'namespace', val: 'foo' }]]
    });
    expect(parseValue('namespace *= foo')).toEqual({
      edgeSelector: [],
      nodeSelector: [[{ op: '*=', prop: 'namespace', val: 'foo' }]]
    });
    expect(parseValue('namespace ^= foo')).toEqual({
      edgeSelector: [],
      nodeSelector: [[{ op: '^=', prop: 'namespace', val: 'foo' }]]
    });
    expect(parseValue('namespace $= foo')).toEqual({
      edgeSelector: [],
      nodeSelector: [[{ op: '$=', prop: 'namespace', val: 'foo' }]]
    });
    expect(parseValue('namespace != foo')).toEqual({
      edgeSelector: [],
      nodeSelector: [[{ op: '!=', prop: 'namespace', val: 'foo' }]]
    });
    expect(parseValue('namespace !*= foo')).toEqual({
      edgeSelector: [],
      nodeSelector: [[{ op: '!*=', prop: 'namespace', val: 'foo' }]]
    });
    expect(parseValue('namespace !^= foo')).toEqual({
      edgeSelector: [],
      nodeSelector: [[{ op: '!^=', prop: 'namespace', val: 'foo' }]]
    });
    expect(parseValue('namespace !$= foo')).toEqual({
      edgeSelector: [],
      nodeSelector: [[{ op: '!$=', prop: 'namespace', val: 'foo' }]]
    });
    expect(parseValue('namespace contains foo')).toEqual({
      edgeSelector: [],
      nodeSelector: [[{ op: '*=', prop: 'namespace', val: 'foo' }]]
    });
    expect(parseValue('namespace startsWith foo')).toEqual({
      edgeSelector: [],
      nodeSelector: [[{ op: '^=', prop: 'namespace', val: 'foo' }]]
    });
    expect(parseValue('namespace endsWith foo')).toEqual({
      edgeSelector: [],
      nodeSelector: [[{ op: '$=', prop: 'namespace', val: 'foo' }]]
    });
    expect(parseValue('namespace not contains foo')).toEqual({
      edgeSelector: [],
      nodeSelector: [[{ op: '!*=', prop: 'namespace', val: 'foo' }]]
    });
    expect(parseValue('namespace not startswith foo')).toEqual({
      edgeSelector: [],
      nodeSelector: [[{ op: '!^=', prop: 'namespace', val: 'foo' }]]
    });
    expect(parseValue('namespace not endswith foo')).toEqual({
      edgeSelector: [],
      nodeSelector: [[{ op: '!$=', prop: 'namespace', val: 'foo' }]]
    });

    // check unary parsing
    expect(parseValue('is healthy')).toEqual({
      edgeSelector: [],
      nodeSelector: [[{ prop: 'healthStatus', val: 'Healthy' }]]
    });
    expect(parseValue('has healthy')).toEqual({
      edgeSelector: [],
      nodeSelector: [[{ prop: 'healthStatus', val: 'Healthy' }]]
    });
    expect(parseValue('! healthy')).toEqual({
      edgeSelector: [],
      nodeSelector: [
        [
          { op: '!=', prop: 'healthStatus', val: 'Healthy' },
          { op: '!=', prop: 'healthStatus', val: 'NA' }
        ]
      ]
    });
    expect(parseValue('!has healthy')).toEqual({
      edgeSelector: [],
      nodeSelector: [
        [
          { op: '!=', prop: 'healthStatus', val: 'Healthy' },
          { op: '!=', prop: 'healthStatus', val: 'NA' }
        ]
      ]
    });
    expect(parseValue('!healthy')).toEqual({
      edgeSelector: [],
      nodeSelector: [
        [
          { op: '!=', prop: 'healthStatus', val: 'Healthy' },
          { op: '!=', prop: 'healthStatus', val: 'NA' }
        ]
      ]
    });
    expect(parseValue('not has healthy')).toEqual({
      edgeSelector: [],
      nodeSelector: [
        [
          { op: '!=', prop: 'healthStatus', val: 'Healthy' },
          { op: '!=', prop: 'healthStatus', val: 'NA' }
        ]
      ]
    });

    // check binary parsing
    expect(parseValue('ns =foo')).toEqual({
      edgeSelector: [],
      nodeSelector: [[{ op: '=', prop: 'namespace', val: 'foo' }]]
    });
    expect(parseValue('ns= foo')).toEqual({
      edgeSelector: [],
      nodeSelector: [[{ op: '=', prop: 'namespace', val: 'foo' }]]
    });
    expect(parseValue('ns  =  foo')).toEqual({
      edgeSelector: [],
      nodeSelector: [[{ op: '=', prop: 'namespace', val: 'foo' }]]
    });
    expect(parseValue('ns=foo')).toEqual({
      edgeSelector: [],
      nodeSelector: [[{ op: '=', prop: 'namespace', val: 'foo' }]]
    });
    expect(parseValue('ns not =foo')).toEqual({
      edgeSelector: [],
      nodeSelector: [[{ op: '!=', prop: 'namespace', val: 'foo' }]]
    });
    expect(parseValue('ns!=foo')).toEqual({
      edgeSelector: [],
      nodeSelector: [[{ op: '!=', prop: 'namespace', val: 'foo' }]]
    });
    expect(parseValue('ns not contains foo')).toEqual({
      edgeSelector: [],
      nodeSelector: [[{ op: '!*=', prop: 'namespace', val: 'foo' }]]
    });
    expect(parseValue('ns !contains foo')).toEqual({
      edgeSelector: [],
      nodeSelector: [[{ op: '!*=', prop: 'namespace', val: 'foo' }]]
    });
    expect(parseValue('ns ! contains foo')).toEqual({
      edgeSelector: [],
      nodeSelector: [[{ op: '!*=', prop: 'namespace', val: 'foo' }]]
    });

    // check composites
    expect(parseValue('ns=foo OR ns=bar')).toEqual({
      edgeSelector: [],
      nodeSelector: [[{ op: '=', prop: 'namespace', val: 'foo' }], [{ op: '=', prop: 'namespace', val: 'bar' }]]
    }); // OR same target
    expect(parseValue('ns=foo AND ns=bar')).toEqual({
      edgeSelector: [],
      nodeSelector: [
        [
          { op: '=', prop: 'namespace', val: 'foo' },
          { op: '=', prop: 'namespace', val: 'bar' }
        ]
      ]
    }); // AND same target
    expect(parseValue('ns=foo OR ns=bar AND name=foo')).toEqual({
      edgeSelector: [],
      nodeSelector: [
        [{ op: '=', prop: 'namespace', val: 'foo' }],
        [
          { op: '=', prop: 'namespace', val: 'bar' },
          { op: '=', prop: 'infraName', val: 'foo' }
        ]
      ]
    }); // AND and OR same target
    /* TODO: Update if/when we have edge targets
    expect(parseValue('ns=foo OR =http')).toEqual('node[namespace = "foo"],edge[protocol = "http"]'); // OR different targets
    expect(parseValue('ns=foo OR protocol=http OR !traffic')).toEqual(
      'node[namespace = "foo"],edge[protocol = "http"],edge[^hasTraffic]'
    ); // OR different targets
    expect(parseValue('ns=foo AND ns=bar OR protocol=http AND !traffic')).toEqual(
      'node[namespace = "foo"][namespace = "bar"],edge[protocol = "http"][^hasTraffic]'
    ); // OR different targets, each with AND
    */

    // check violations
    expect(parseValue('foo')).toEqual({ edgeSelector: undefined, nodeSelector: undefined }); // invalid unary
    expect(parseValue('!foo')).toEqual({ edgeSelector: undefined, nodeSelector: undefined }); // invalid negated unary
    expect(parseValue('node = foo')).toEqual({ edgeSelector: undefined, nodeSelector: undefined }); // invalid node type
  });
});
