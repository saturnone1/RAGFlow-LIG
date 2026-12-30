/*
 *  Copyright 2026 The InfiniFlow Authors. All Rights Reserved.
 *
 *  Licensed under the Apache License, Version 2.0 (the "License");
 *  you may not use this file except in compliance with the License.
 *  You may obtain a copy of the License at
 *
 *      http://www.apache.org/licenses/LICENSE-2.0
 *
 *  Unless required by applicable law or agreed to in writing, software
 *  distributed under the License is distributed on an "AS IS" BASIS,
 *  WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 *  See the License for the specific language governing permissions and
 *  limitations under the License.
 */

/* oxlint-disable guard-for-in */
import { AxiosRequestConfig, AxiosResponse } from 'axios';
import { isObject } from 'lodash';
import request from './next-request';

export function registerNextServer<T extends string>(
  requestRecord: Record<
    T,
    Omit<AxiosRequestConfig, 'url' | 'method'> & {
      url: string | ((...args: Array<any>) => string);
      method: string;
      skipErrorCodes?: number[] | readonly number[];
    }
  >,
) {
  type Server = Record<
    T,
    (
      config?:
        | AxiosRequestConfig<any>
        | Record<string, any>
        | string
        | number
        | boolean
        | undefined,
      useAxiosNativeConfig?: boolean,
    ) => Promise<AxiosResponse<any, any>>
  >;
  const server: Server = {} as Server;

  for (const name in requestRecord) {
    if (Object.prototype.hasOwnProperty.call(requestRecord, name)) {
      const { url, method, ...defaults } = requestRecord[name];
      server[name] = (config, useAxiosNativeConfig = false) => {
        const queryOnly = ['get', 'head'].includes(method.toLowerCase());
        const nextConfig = useAxiosNativeConfig
          ? config
          : queryOnly
            ? { params: isObject(config) ? config : undefined }
            : { data: config };
        const finalConfig = isObject(nextConfig) ? nextConfig : {};
        const nextUrl = typeof url === 'function' ? url(config) : url;
        return request({ ...defaults, url: nextUrl, method, ...finalConfig });
      };
    }
  }

  return server;
}
