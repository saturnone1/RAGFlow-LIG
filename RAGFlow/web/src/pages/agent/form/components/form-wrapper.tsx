import { cn } from '@/lib/utils';
import type { FormEventHandler, ReactNode } from 'react';

type FormProps = {
  children: ReactNode;
  className?: string;
  onSubmit?: FormEventHandler<HTMLFormElement>;
};

// Auto-saved operator panels are field groups, including when embedded in a
// dataset's save form. Only explicit submit handlers require a real form.
export function FormWrapper({ children, className, onSubmit }: FormProps) {
  const classes = cn('space-y-6 p-4', className);
  if (!onSubmit) return <div className={classes}>{children}</div>;
  return (
    <form className={classes} autoComplete="off" onSubmit={onSubmit}>
      {children}
    </form>
  );
}
