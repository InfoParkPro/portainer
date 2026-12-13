import { useState } from 'react';
import { QRCodeSVG } from 'qrcode.react';

import { Button } from '@@/buttons';
import { CopyButton } from '@@/buttons/CopyButton';
import { FormError } from '@@/form-components/FormError';
import { FormControl } from '@@/form-components/FormControl';
import { Input } from '@@/form-components/Input';
import { Modal } from '@@/modals';

import {
  useConfirmTwoFactorElevationMutation,
  useSetupTwoFactorElevationMutation,
} from '../../access-tokens/queries/useTwoFactorElevation';

type SetupStep = 'start' | 'verify' | 'recovery';

export function TwoFactorElevationSetupModal({
  onClose,
}: {
  onClose: () => void;
}) {
  const setupMutation = useSetupTwoFactorElevationMutation();
  const confirmMutation = useConfirmTwoFactorElevationMutation();
  const [step, setStep] = useState<SetupStep>('start');
  const [ownSecret, setOwnSecret] = useState('');
  const [code, setCode] = useState('');
  const [recoveryCodes, setRecoveryCodes] = useState<string[]>([]);

  const setup = setupMutation.data;

  return (
    <Modal
      aria-label="Set up two-factor elevation"
      onDismiss={onClose}
      size="lg"
    >
      <Modal.Header
        title={
          step === 'recovery'
            ? 'Store your recovery codes'
            : 'Set up two-factor elevation'
        }
      />
      <Modal.Body>
        {step === 'start' && (
          <>
            <p>
              Add an entry to Google Authenticator (or any other authenticator
              app) and confirm a code to finish. To use one authenticator entry
              for several Portainer instances, enter the same secret on each of
              them.
            </p>
            <FormControl
              inputId="two-factor-own-secret"
              label="Use my own secret (optional, base32)"
              size="vertical"
            >
              <Input
                id="two-factor-own-secret"
                value={ownSecret}
                onChange={(e) => setOwnSecret(e.target.value)}
                placeholder="leave empty to generate a new secret"
                data-cy="two-factor-elevation-own-secret"
              />
            </FormControl>
            <FormError>
              {(setupMutation.error as Error | undefined)?.message}
            </FormError>
            <div className="mt-4 flex justify-end gap-2">
              <Button
                onClick={onClose}
                color="light"
                data-cy="two-factor-elevation-cancel"
              >
                Cancel
              </Button>
              <Button
                disabled={setupMutation.isLoading}
                onClick={() =>
                  setupMutation.mutate(ownSecret.trim() || undefined, {
                    onSuccess: () => setStep('verify'),
                  })
                }
                data-cy="two-factor-elevation-generate"
              >
                {ownSecret.trim() ? 'Use this secret' : 'Generate secret'}
              </Button>
            </div>
          </>
        )}

        {step === 'verify' && setup && (
          <>
            <p>Scan the QR code or enter the setup key manually.</p>
            <div className="flex flex-wrap items-start gap-4">
              <div
                className="inline-block bg-white p-2"
                data-cy="two-factor-elevation-qr"
              >
                <QRCodeSVG value={setup.uri} size={160} level="M" />
              </div>
              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-2">
                  <code
                    className="break-all"
                    data-cy="two-factor-elevation-secret"
                  >
                    {setup.secret}
                  </code>
                  <CopyButton
                    copyText={setup.secret}
                    data-cy="two-factor-elevation-copy-secret"
                  />
                </div>
                <FormControl
                  inputId="two-factor-code"
                  label="Code from the authenticator"
                  size="vertical"
                  className="mt-3"
                >
                  <Input
                    id="two-factor-code"
                    value={code}
                    onChange={(e) => setCode(e.target.value.replace(/\D/g, ''))}
                    maxLength={6}
                    inputMode="numeric"
                    autoComplete="one-time-code"
                    data-cy="two-factor-elevation-code"
                  />
                </FormControl>
                <FormError>
                  {(confirmMutation.error as Error | undefined)?.message}
                </FormError>
              </div>
            </div>
            <div className="mt-4 flex justify-end gap-2">
              <Button
                onClick={onClose}
                color="light"
                data-cy="two-factor-elevation-cancel"
              >
                Cancel
              </Button>
              <Button
                disabled={confirmMutation.isLoading || code.length !== 6}
                onClick={() =>
                  confirmMutation.mutate(
                    { secret: setup.secret, code },
                    {
                      onSuccess: (data) => {
                        setRecoveryCodes(data.recoveryCodes);
                        setStep('recovery');
                      },
                    }
                  )
                }
                data-cy="two-factor-elevation-enable"
              >
                Enable
              </Button>
            </div>
          </>
        )}

        {step === 'recovery' && (
          <>
            <p>
              Two-factor elevation is enabled. Store these one-time recovery
              codes in a safe place: each one can replace an authenticator code
              once if your phone is not available. They are not shown again.
            </p>
            <ul
              className="font-monospace list-unstyled p-3"
              data-cy="two-factor-elevation-recovery-codes"
            >
              {recoveryCodes.map((recoveryCode) => (
                <li key={recoveryCode}>{recoveryCode}</li>
              ))}
            </ul>
            <div className="flex justify-end gap-2">
              <CopyButton
                copyText={recoveryCodes.join('\n')}
                color="light"
                data-cy="two-factor-elevation-copy-recovery-codes"
              >
                Copy all codes
              </CopyButton>
              <Button onClick={onClose} data-cy="two-factor-elevation-done">
                I stored the codes
              </Button>
            </div>
          </>
        )}
      </Modal.Body>
    </Modal>
  );
}
