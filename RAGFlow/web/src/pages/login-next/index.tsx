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

import { useAuth, useOAuthLoginError } from '@/hooks/auth-hooks';
import { useNavigatePage } from '@/hooks/logic-hooks/navigate-hooks';
import { useLogin, useRegister } from '@/hooks/use-login-request';
import { useSystemConfig } from '@/hooks/use-system-request';
import { rsaPsw } from '@/utils';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { BrandLoginShell } from '@/brand/brand-login-shell';
import { Button, ButtonLoading } from '@/components/ui/button';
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
import { cn } from '@/lib/utils';
import { zodResolver } from '@hookform/resolvers/zod';
import { useForm, UseFormReturn } from 'react-hook-form';
import { z } from 'zod';
import { NICKNAME_PATTERN } from '../user-setting/profile/constants';
import { LanguageSwitch } from './language-switch';
import { LoginChannels } from './login-channels';

type LoginFormContentProps = {
  title: string;
  form: UseFormReturn<any>;
  loading: boolean;
  onCheck: (params: any) => Promise<void>;
  changeTitle: () => void;
  registerEnabled: boolean;
  t: ReturnType<typeof useTranslation>['t'];
};

function LoginFormContent({
  title,
  form,
  loading,
  onCheck,
  changeTitle,
  registerEnabled,
  t,
}: LoginFormContentProps) {
  return (
    <div className="flex flex-col items-center justify-center w-full">
      <div className="text-center mb-8">
        <h2 className="text-xl font-semibold text-text-primary">
          {title === 'login' ? t('loginTitle') : t('signUpTitle')}
        </h2>
      </div>
      <div className="lig-login-card w-full max-w-[540px] bg-bg-component pt-14 pl-10 pr-10 pb-2">
        <Form {...form}>
          <form
            className="flex flex-col gap-8 text-text-primary "
            data-testid="auth-form"
            data-active="true"
            onSubmit={form.handleSubmit(onCheck)}
          >
            <FormField
              control={form.control}
              name="email"
              render={({ field }) => (
                <FormItem>
                  <FormLabel required>{t('emailLabel')}</FormLabel>
                  <FormControl>
                    <Input
                      data-testid="auth-email"
                      placeholder={t('emailPlaceholder')}
                      autoComplete="email"
                      {...field}
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            {title === 'register' && (
              <FormField
                control={form.control}
                name="nickname"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel required>{t('nicknameLabel')}</FormLabel>
                    <FormControl>
                      <Input
                        data-testid="auth-nickname"
                        placeholder={t('nicknamePlaceholder')}
                        autoComplete="username"
                        {...field}
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
            )}

            <FormField
              control={form.control}
              name="password"
              render={({ field }) => (
                <FormItem>
                  <FormLabel required>{t('passwordLabel')}</FormLabel>
                  <FormControl>
                    <div className="relative">
                      <Input
                        data-testid="auth-password"
                        type={'password'}
                        placeholder={t('passwordPlaceholder')}
                        autoComplete={
                          title === 'login'
                            ? 'current-password'
                            : 'new-password'
                        }
                        {...field}
                      />
                    </div>
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />

            {title === 'login' && (
              <FormField
                control={form.control}
                name="remember"
                render={({ field }) => (
                  <FormItem>
                    <div className="flex gap-2 group">
                      <FormControl>
                        <Checkbox
                          checked={field.value}
                          onCheckedChange={(checked) => {
                            field.onChange(checked);
                          }}
                          className="group-hover:border-border-default group-hover:bg-border-button"
                        />
                      </FormControl>
                      <FormLabel
                        className={cn('cursor-pointer', {
                          'text-text-disabled': !field.value,
                          'text-text-primary': field.value,
                        })}
                      >
                        {t('rememberMe')}
                      </FormLabel>
                    </div>
                    <FormMessage />
                  </FormItem>
                )}
              />
            )}
            <ButtonLoading
              data-testid="auth-submit"
              type="submit"
              loading={loading}
              className="lig-primary-button w-full my-8"
            >
              {title === 'login' ? t('login') : t('continue')}
            </ButtonLoading>
          </form>
        </Form>

        {title === 'login' && <LoginChannels />}

        <div className="mt-10 flex items-center justify-between gap-4">
          <LanguageSwitch />
          {(title === 'register' || (title === 'login' && registerEnabled)) && (
            <p className="min-w-0 text-right text-text-disabled text-sm">
              {title === 'login' ? t('signInTip') : t('signUpTip')}
              <Button
                data-testid={
                  title === 'login'
                    ? 'auth-toggle-register'
                    : 'auth-toggle-login'
                }
                variant={'transparent'}
                onClick={changeTitle}
                className="text-accent-primary/90 hover:text-accent-primary hover:bg-transparent font-medium border-none transition-colors duration-200"
              >
                {title === 'login' ? t('signUp') : t('login')}
              </Button>
            </p>
          )}
        </div>
      </div>
    </div>
  );
}

const Login = () => {
  const [title, setTitle] = useState('login');
  const { navigateToHome } = useNavigatePage();
  const { login, loading: signLoading } = useLogin();
  const { register, loading: registerLoading } = useRegister();
  const { t } = useTranslation('translation', { keyPrefix: 'login' });
  const { t: tSetting } = useTranslation('translation', {
    keyPrefix: 'setting',
  });

  const loading = signLoading || registerLoading;
  const { config } = useSystemConfig();
  const registerEnabled =
    config?.registerEnabled === 1 || config?.registerEnabled === true;

  const { isLogin } = useAuth();
  useOAuthLoginError();
  useEffect(() => {
    if (isLogin) {
      navigateToHome();
    }
  }, [isLogin, navigateToHome]);

  const tInvalidEmail = useTranslation().t('interfaceText.invalidEmail');
  const FormSchema = z
    .object({
      nickname: z.string(),
      email: z
        .string()
        .email({ message: tInvalidEmail })
        .min(1, { message: t('emailPlaceholder') }),
      password: z.string().min(1, { message: t('passwordPlaceholder') }),
      remember: z.boolean().optional(),
    })
    .superRefine((data, ctx) => {
      if (title !== 'register') return;
      if (!data.nickname) {
        ctx.addIssue({
          path: ['nickname'],
          message: t('nicknamePlaceholder'),
          code: z.ZodIssueCode.custom,
        });
        return;
      }
      if (!NICKNAME_PATTERN.test(data.nickname)) {
        ctx.addIssue({
          path: ['nickname'],
          message: tSetting('usernameInvalidCharacters'),
          code: z.ZodIssueCode.custom,
        });
      }
    });
  type FormValues = z.infer<typeof FormSchema>;
  const form = useForm<FormValues>({
    defaultValues: {
      nickname: '',
      email: '',
      password: '',
      remember: false,
    },
    resolver: zodResolver(FormSchema),
  });

  const changeTitle = () => {
    if (title === 'login' && !registerEnabled) return;
    form.clearErrors();
    form.setValue('password', '');
    setTitle(title === 'login' ? 'register' : 'login');
  };

  const onCheck = async (params: FormValues) => {
    try {
      const rsaPassWord = rsaPsw(params.password) as string;

      if (title === 'login') {
        const code = await login({
          email: `${params.email}`.trim(),
          password: rsaPassWord,
        });
        if (code === 0) {
          navigateToHome();
        }
      } else {
        const code = await register({
          nickname: params.nickname ?? '',
          email: params.email,
          password: rsaPassWord,
        });
        if (code === 0) {
          form.setValue('password', '');
          setTitle('login');
        }
      }
    } catch (errorInfo) {
      console.error('Failed:', errorInfo);
    }
  };

  return (
    <BrandLoginShell>
      <div className="relative flex min-w-0 flex-col items-center justify-center">
        <LoginFormContent
          title={title}
          form={form}
          loading={loading}
          onCheck={onCheck}
          changeTitle={changeTitle}
          registerEnabled={registerEnabled}
          t={t}
        />
      </div>
    </BrandLoginShell>
  );
};


export default Login;
