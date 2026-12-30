import { fireEvent, render, screen } from '@testing-library/react';
import { Input } from './input';
import { useState } from 'react';

jest.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));

it('accepts a long API credential without truncating or adding a DOM length limit', () => {
  const changed = jest.fn();
  const key = 'public-test-only.' + 'jwt-segment'.repeat(2048);
  function CredentialField() {
    const [value, setValue] = useState('');
    return <Input type="password" aria-label="API key" value={value} onChange={event => {
      setValue(event.target.value);
      changed(event.target.value);
    }} />;
  }
  render(<CredentialField />);
  const input = screen.getByLabelText('API key');
  expect(input).not.toHaveAttribute('maxlength');
  fireEvent.change(input, { target: { value: key } });
  expect(input).toHaveValue(key);
  expect(changed).toHaveBeenLastCalledWith(key);
});
