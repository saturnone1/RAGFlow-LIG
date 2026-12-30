import { fireEvent, render, screen } from '@testing-library/react';
import { FormProvider, useForm } from 'react-hook-form';
import { FormFieldType, generateSchema, RenderField } from './dynamic-form';

describe('dynamic form field contracts', () => {
  it('validates nested schema branches without losing sibling fields', () => {
    const schema = generateSchema([
      {
        name: 'provider.auth.key',
        label: 'Key',
        type: FormFieldType.Text,
        required: true,
      },
      {
        name: 'provider.auth.secret',
        label: 'Secret',
        type: FormFieldType.Text,
        required: true,
      },
      { name: 'provider.port', label: 'Port', type: FormFieldType.Number },
    ]);
    expect(
      schema.safeParse({
        provider: { auth: { key: 'k', secret: 's' }, port: 8080 },
      }).success,
    ).toBe(true);
    expect(
      schema.safeParse({
        provider: { auth: { key: 'k', secret: '' }, port: 8080 },
      }).success,
    ).toBe(false);
  });

  it('provides real controller values to custom fields with a hidden label', () => {
    function CustomForm() {
      const form = useForm({ defaultValues: { endpoint: 'initial' } });
      return (
        <FormProvider {...form}>
          <RenderField
            field={{
              name: 'endpoint',
              label: 'Hidden endpoint',
              hideLabel: true,
              type: FormFieldType.Custom,
              render: (props) => <input aria-label="endpoint" {...props} />,
            }}
          />
        </FormProvider>
      );
    }
    render(<CustomForm />);
    expect(screen.queryByText('Hidden endpoint')).not.toBeInTheDocument();
    const input = screen.getByRole('textbox', { name: 'endpoint' });
    expect(input).toHaveValue('initial');
    fireEvent.change(input, { target: { value: 'updated' } });
    expect(input).toHaveValue('updated');
  });
});
