import { fireEvent, render, screen } from '@testing-library/react';
import { FormWrapper } from './form-wrapper';

it('embeds an operator group without nesting forms or intercepting dataset save', () => {
  const submit = jest.fn((event) => event.preventDefault());
  const { container } = render(
    <form onSubmit={submit}>
      <FormWrapper>
        <input aria-label="operator" defaultValue="value" />
      </FormWrapper>
      <button type="submit">Save dataset</button>
    </form>,
  );
  expect(container.querySelectorAll('form')).toHaveLength(1);
  fireEvent.click(screen.getByText('Save dataset'));
  expect(submit).toHaveBeenCalledTimes(1);
});

it('keeps explicit operator submit behavior', () => {
  const submit = jest.fn((event) => event.preventDefault());
  render(
    <FormWrapper onSubmit={submit}>
      <button type="submit">Execute query</button>
    </FormWrapper>,
  );
  fireEvent.click(screen.getByText('Execute query'));
  expect(submit).toHaveBeenCalledTimes(1);
});
