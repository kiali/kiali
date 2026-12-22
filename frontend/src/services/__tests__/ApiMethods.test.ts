import { http, HttpResponse } from 'msw/http';

import * as API from '../Api';
import * as Auth from '../../types/Auth';
import {
  createTestMswServer,
  getHeader,
  headersToRecord,
  startTestMswServer,
  stopTestMswServer
} from 'test-utils/mswServer';

type CapturedRequest = { headers: Record<string, string>; method: string };

describe('#getHeaders via public API calls', () => {
  const captured: CapturedRequest[] = [];

  const server = createTestMswServer(
    http.all('*', ({ request }) => {
      captured.push({ headers: headersToRecord(request.headers), method: request.method });
      return HttpResponse.json({});
    })
  );

  beforeAll(() => {
    startTestMswServer(server);
  });

  beforeEach(() => {
    captured.length = 0;
  });

  afterEach(() => {
    server.resetHandlers();
    rstest.restoreAllMocks();
  });

  afterAll(() => {
    stopTestMswServer(server);
  });

  const findLastRequest = (method: string): CapturedRequest | undefined => {
    const matches = captured.filter(r => r.method === method);
    return matches[matches.length - 1];
  };

  const expectLastRequestHeaders = (method: string): Record<string, string> => {
    const request = findLastRequest(method);
    expect(request).toBeDefined();
    return request!.headers;
  };

  it('should include Kiali-UI and Content-Type on GET requests', async () => {
    await API.getStatus();

    const headers = expectLastRequestHeaders('GET');
    expect(getHeader(headers, 'Kiali-UI')).toBe('true');
    expect(getHeader(headers, 'Content-Type')).toBe('application/json');
    expect(getHeader(headers, 'X-Auth-Type-Kiali-UI')).toBe('1');
  });

  it('should not include X-CSRFToken on GET requests', async () => {
    rstest.spyOn(Auth, 'getCSRFToken').mockReturnValue('test-csrf-token');

    await API.getStatus();

    expect(getHeader(expectLastRequestHeaders('GET'), 'X-CSRFToken')).toBeUndefined();
  });

  it('should include X-CSRFToken on non-GET requests when token exists', async () => {
    rstest.spyOn(Auth, 'getCSRFToken').mockReturnValue('test-csrf-token');

    await API.createIstioConfigDetail(
      'test-ns',
      { Group: 'networking.istio.io', Version: 'v1', Kind: 'VirtualService' },
      '{}'
    );

    expect(getHeader(expectLastRequestHeaders('POST'), 'X-CSRFToken')).toBe('test-csrf-token');
  });

  it('should not include X-CSRFToken on non-GET requests when token is undefined', async () => {
    rstest.spyOn(Auth, 'getCSRFToken').mockReturnValue(undefined);

    await API.createIstioConfigDetail(
      'test-ns',
      { Group: 'networking.istio.io', Version: 'v1', Kind: 'VirtualService' },
      '{}'
    );

    expect(getHeader(expectLastRequestHeaders('POST'), 'X-CSRFToken')).toBeUndefined();
  });

  it('should use url-encoded Content-Type for login', async () => {
    await API.login({ username: 'admin', password: 'admin', token: '' });

    const headers = expectLastRequestHeaders('POST');
    expect(getHeader(headers, 'Content-Type')).toBe('application/x-www-form-urlencoded');
    expect(getHeader(headers, 'Kiali-UI')).toBe('true');
  });
});

describe('#GetErrorString', () => {
  it('should return an error message with status', () => {
    const axErr: any = {
      config: { method: 'GET' },
      name: 'ApiError',
      message: 'Error in Response',
      response: {
        data: null,
        status: 400,
        statusText: 'InternalError',
        headers: null,
        config: {}
      }
    };

    expect(API.getErrorString(axErr)).toEqual(`InternalError`);
  });

  it('should return an error message with data', () => {
    const responseServerError = 'Internal Error';
    const axErr: any = {
      config: { method: 'GET' },
      name: 'ApiError',
      message: 'Error in Response',
      response: {
        data: { error: responseServerError },
        status: 400,
        statusText: 'InternalError',
        headers: null,
        config: {}
      }
    };

    expect(API.getErrorString(axErr)).toEqual(`${responseServerError}`);
  });

  it('should return a detail error message with data', () => {
    const responseServerError = 'Internal Error';
    const responseServerDetail = 'Error Detail';
    const axErr: any = {
      config: { method: 'GET' },
      name: 'ApiError',
      message: 'Error in Response',
      response: {
        data: { error: responseServerError, detail: responseServerDetail },
        status: 400,
        statusText: 'InternalError',
        headers: null,
        config: {}
      }
    };

    expect(API.getErrorDetail(axErr)).toEqual(`${responseServerDetail}`);
  });

  it('should return specific error message for unauthorized', () => {
    const axErr: any = {
      config: { method: 'GET' },
      name: 'ApiError',
      message: 'Error in Response',
      response: {
        data: null,
        status: 401,
        statusText: 'Unauthorized',
        headers: null,
        config: {}
      }
    };

    expect(API.getErrorString(axErr)).toEqual(`Unauthorized: Has your session expired? Try logging in again.`);
  });
});
