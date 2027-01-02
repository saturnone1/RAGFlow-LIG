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

import { type AxiosResponseHeaders } from 'axios';
import { useContext, useEffect, useId } from 'react';
import { useForm } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router';

import { useMutation } from '@tanstack/react-query';

import { zodResolver } from '@hookform/resolvers/zod';
import { z } from 'zod';

import { BrandLoginShell } from '@/brand/brand-login-shell';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardFooter } from '@/components/ui/card';
import { Checkbox } from '@/components/ui/checkbox';
import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form';
import { Input } from '@/components/ui/input';
import { Authorization } from '@/constants/authorization';

import { useAuth } from '@/hooks/auth-hooks';
import { cn } from '@/lib/utils';
import { Routes } from '@/routes';
import { rsaPsw } from '@/utils';
import { adminStorage } from '@/utils/authorization-util';

import { login } from '@/services/admin-service';

import ThemeSwitch from '../../components/theme-switch';

import { CurrentUserInfoContext } from './layouts/root-layout';

function AdminLogin() {
  const navigate = useNavigate();
  const [, setCurrentUserInfo] = useContext(CurrentUserInfoContext);
  const { t } = useTranslation('translation', { keyPrefix: 'login' });
  const { isLogin } = useAuth(adminStorage);

  const loginMutation = useMutation({
    mutationKey: ['adminLogin'],
    mutationFn: async (params: { email: string; password: string }) => {
      const rsaPassWord = rsaPsw(params.password) as string;
      return await login({
        email: params.email,
        password: rsaPassWord,
      });
    },
    onSuccess: (request) => {
      const { data: req, headers } = request;

      if (req?.code === 0) {
        const authorization = (headers as AxiosResponseHeaders)?.get(
          Authorization,
        );

        // Lift to global user info context
        setCurrentUserInfo({
          userInfo: req.data,
          source: 'serverRequest',
        });

        adminStorage.saveLoginCredentials({
          authorization: authorization as string,
          userInfo: JSON.stringify({
            ...req.data,
            name: req.data.nickname,
          }),
        });

        navigate('/admin/services');
      }
    },
    retry: false,
  });

  const loading = loginMutation.isPending;

  useEffect(() => {
    if (isLogin) {
      navigate(Routes.AdminServices);
    }
  }, [isLogin, navigate]);

  const FormSchema = z.object({
    email: z
      .string()
      .email()
      .min(1, { message: t('emailPlaceholder') }),
    password: z.string().min(1, { message: t('passwordPlaceholder') }),
    remember: z.boolean().optional(),
  });

  const formId = useId();
  const form = useForm({
    defaultValues: {
      email: '',
      password: '',
      remember: false,
    },
    resolver: zodResolver(FormSchema),
  });
  const handleLogin = (values: z.infer<typeof FormSchema>) =>
    loginMutation.mutate(values);

  return (
    <BrandLoginShell>
      <h1 className="text-xl font-semibold text-center mb-8">
        {t('loginTitle', { keyPrefix: 'admin' })}
      </h1>
      <div className="w-full max-w-[540px]">
        <Card className="lig-login-card w-full bg-bg-component">
          <CardContent className="px-10 pt-14 pb-10">
            <Form {...form}>
              <form
                id={formId}
                className="space-y-8 text-text-primary"
                onSubmit={form.handleSubmit(handleLogin)}
              >
                <FormField
                  control={form.control}
                  name="email"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel required>{t('emailLabel')}</FormLabel>

                      <FormControl>
                        <Input
                          className="h-10"
                          placeholder={t('emailPlaceholder')}
                          autoComplete="email"
                          {...field}
                        />
                      </FormControl>

                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name="password"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel required>{t('passwordLabel')}</FormLabel>

                      <FormControl>
                        <Input
                          {...field}
                          className="h-10"
                          type="password"
                          placeholder={t('passwordPlaceholder')}
                          autoComplete="current-password"
                        />
                      </FormControl>

                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name="remember"
                  render={({ field }) => (
                    <FormItem className="!mt-5">
                      <FormLabel
                        className={cn(
                          'transition-colors',
                          field.value
                            ? 'text-text-primary'
                            : 'text-text-secondary',
                        )}
                      >
                        <FormControl>
                          <Checkbox
                            checked={field.value}
                            onCheckedChange={field.onChange}
                          />
                        </FormControl>

                        <span className="ml-2">{t('rememberMe')}</span>
                      </FormLabel>
                    </FormItem>
                  )}
                />
              </form>
            </Form>
          </CardContent>

          <CardFooter className="px-10 pt-8 pb-14">
            <Button
              form={formId}
              variant="default"
              size="lg"
              block
              type="submit"
              className="lig-primary-button font-medium"
              loading={loading}
            >
              {t('login')}
            </Button>
          </CardFooter>
        </Card>

        <div className="mt-8 flex justify-center">
          <ThemeSwitch />
        </div>
      </div>
    </BrandLoginShell>
  );
}

export default AdminLogin;
