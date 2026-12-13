import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { render, screen, waitFor, within } from '@testing-library/react';
import { vi } from 'vitest';

import { server } from '@/setup-tests/server';
import { suppressConsoleLogs } from '@/setup-tests/suppress-console';
import { withTestQueryProvider } from '@/react/test-utils/withTestQuery';
import { withUserProvider } from '@/react/test-utils/withUserProvider';
import { UserViewModel } from '@/portainer/models/user';

import { TwoFactorElevation } from './TwoFactorElevation';

vi.mock('@@/modals/confirm', () => ({
  confirmDestructive: vi.fn(() => Promise.resolve(true)),
}));

const statusUrl = '/api/users/me/totp';

const enabledStatus = { enabled: true, recoveryCodesRemaining: 7 };
const disabledStatus = { enabled: false, recoveryCodesRemaining: 0 };

function mockStatus(initial: typeof enabledStatus) {
  // the handler reads the current value so tests can flip the status mid-flight
  const state = { status: initial };
  server.use(http.get(statusUrl, () => HttpResponse.json(state.status)));
  return state;
}

function renderComponent() {
  const user = new UserViewModel({ Username: 'admin', Id: 1 });
  const Wrapped = withTestQueryProvider(
    withUserProvider(TwoFactorElevation, user)
  );
  return render(<Wrapped />);
}

test('offers setup when two-factor elevation is disabled', async () => {
  mockStatus(disabledStatus);
  renderComponent();

  expect(
    await screen.findByRole('button', { name: 'Set up two-factor elevation' })
  ).toBeVisible();
});

test('walks through setup: generate, verify a code, show recovery codes once', async () => {
  suppressConsoleLogs();
  const state = mockStatus(disabledStatus);
  server.use(
    http.post(`${statusUrl}/setup`, async ({ request }) => {
      const body = (await request.json()) as { secret: string };
      expect(body.secret).toBe('');
      return HttpResponse.json({
        secret: 'JBSWY3DPEHPK3PXP',
        uri: 'otpauth://totp/Portainer:admin?secret=JBSWY3DPEHPK3PXP',
      });
    }),
    http.post(`${statusUrl}/confirm`, async ({ request }) => {
      const body = (await request.json()) as { secret: string; code: string };
      if (body.code !== '123456') {
        return HttpResponse.json({ message: 'Invalid code' }, { status: 403 });
      }
      state.status = enabledStatus;
      return HttpResponse.json({ recoveryCodes: ['abcd', 'efgh'] });
    })
  );

  const { container } = renderComponent();
  const user = userEvent.setup();

  await user.click(
    await screen.findByRole('button', { name: 'Set up two-factor elevation' })
  );
  await user.click(screen.getByTestId('two-factor-elevation-generate'));

  expect(
    await screen.findByTestId('two-factor-elevation-secret')
  ).toHaveTextContent('JBSWY3DPEHPK3PXP');
  expect(
    screen.getByTestId('two-factor-elevation-qr').querySelector('svg')
  ).toBeTruthy();

  // the enable button waits for a complete code
  expect(screen.getByTestId('two-factor-elevation-enable')).toBeDisabled();
  await user.type(screen.getByTestId('two-factor-elevation-code'), '12');
  expect(screen.getByTestId('two-factor-elevation-enable')).toBeDisabled();
  await user.type(screen.getByTestId('two-factor-elevation-code'), '3450');
  await user.click(screen.getByTestId('two-factor-elevation-enable'));
  expect(await screen.findByText(/Invalid code/)).toBeTruthy();

  await user.clear(screen.getByTestId('two-factor-elevation-code'));
  await user.type(screen.getByTestId('two-factor-elevation-code'), '123456');
  await user.click(screen.getByTestId('two-factor-elevation-enable'));

  const codes = await screen.findByTestId(
    'two-factor-elevation-recovery-codes'
  );
  expect(within(codes).getByText('abcd')).toBeTruthy();
  expect(within(codes).getByText('efgh')).toBeTruthy();

  await user.click(screen.getByTestId('two-factor-elevation-done'));

  await waitFor(() => {
    expect(
      screen.getByTestId('two-factor-elevation-recovery-remaining')
    ).toHaveTextContent('7 recovery codes remaining');
  });
  expect(screen.getByText('Enabled')).toBeTruthy();
  expect(
    container.querySelector('[data-cy="two-factor-elevation-setup"]')
  ).toBeNull();
});

test('accepts a user supplied secret', async () => {
  mockStatus(disabledStatus);
  server.use(
    http.post(`${statusUrl}/setup`, async ({ request }) => {
      const body = (await request.json()) as { secret: string };
      return HttpResponse.json({
        secret: body.secret,
        uri: `otpauth://totp/x?secret=${body.secret}`,
      });
    })
  );

  renderComponent();
  const user = userEvent.setup();

  await user.click(
    await screen.findByRole('button', { name: 'Set up two-factor elevation' })
  );
  await user.type(
    screen.getByTestId('two-factor-elevation-own-secret'),
    'jbsw y3dp ehpk 3pxp'
  );
  await user.click(screen.getByTestId('two-factor-elevation-generate'));

  expect(
    await screen.findByTestId('two-factor-elevation-secret')
  ).toHaveTextContent('jbsw y3dp ehpk 3pxp');
});

test('shows the enabled state and disables on request', async () => {
  const state = mockStatus(enabledStatus);
  let deleteCalls = 0;
  server.use(
    http.delete(statusUrl, () => {
      deleteCalls += 1;
      state.status = disabledStatus;
      return new HttpResponse(null, { status: 204 });
    })
  );

  renderComponent();
  const user = userEvent.setup();

  expect(
    await screen.findByTestId('two-factor-elevation-recovery-remaining')
  ).toHaveTextContent('7 recovery codes remaining');
  expect(screen.getByText('Enabled')).toBeTruthy();

  await user.click(screen.getByTestId('two-factor-elevation-disable'));
  await waitFor(() => expect(deleteCalls).toBe(1));

  expect(
    await screen.findByRole('button', { name: 'Set up two-factor elevation' })
  ).toBeVisible();
});
