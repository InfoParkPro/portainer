import { useState } from 'react';
import { ShieldCheck } from 'lucide-react';

import * as notifications from '@/portainer/services/notifications';

import { Badge } from '@@/Badge';
import { Button } from '@@/buttons';
import { confirmDestructive } from '@@/modals/confirm';
import { buildConfirmButton } from '@@/modals/utils';
import { TextTip } from '@@/Tip/TextTip';
import { Widget, WidgetBody, WidgetTitle } from '@@/Widget';

import {
  useDisableTwoFactorElevationMutation,
  useTwoFactorElevationStatus,
} from '../../access-tokens/queries/useTwoFactorElevation';

import { TwoFactorElevationSetupModal } from './TwoFactorElevationSetupModal';

export function TwoFactorElevation() {
  const status = useTwoFactorElevationStatus();
  const disableMutation = useDisableTwoFactorElevationMutation();
  const [setupOpen, setSetupOpen] = useState(false);

  const enabled = !!status.data?.enabled;
  const recoveryCodesRemaining = status.data?.recoveryCodesRemaining ?? 0;

  return (
    <div className="row">
      <div className="col-sm-12">
        <Widget>
          <WidgetTitle icon={ShieldCheck} title="Two-factor elevation" />
          <WidgetBody>
            <p className="small text-muted">
              Agents working with an access token limited to Read or Power can
              raise it to Manage for 30 minutes or 1 hour by presenting a fresh
              code from your authenticator app, or one of the one-time recovery
              codes. Every elevation is recorded in the user activity log and
              expires on its own. While elevated, the token still cannot manage
              users, access tokens or these settings.
            </p>

            <div className="flex flex-wrap items-center gap-2">
              {status.isLoading && (
                <span className="small text-muted">Loading…</span>
              )}
              {!status.isLoading && !enabled && (
                <Button
                  onClick={() => setSetupOpen(true)}
                  data-cy="two-factor-elevation-setup"
                >
                  Set up two-factor elevation
                </Button>
              )}
              {enabled && (
                <>
                  <Badge type="success">Enabled</Badge>
                  <span
                    className="small text-muted"
                    data-cy="two-factor-elevation-recovery-remaining"
                  >
                    {recoveryCodesRemaining} recovery{' '}
                    {recoveryCodesRemaining === 1 ? 'code' : 'codes'} remaining
                  </span>
                  <Button
                    color="dangerlight"
                    size="small"
                    disabled={disableMutation.isLoading}
                    onClick={async () => {
                      const confirmed = await confirmDestructive({
                        title: 'Disable two-factor elevation?',
                        message:
                          'Agents will no longer be able to elevate their access tokens with a code. Running elevations are not affected. The secret and the recovery codes are deleted.',
                        confirmButton: buildConfirmButton(
                          'Disable',
                          'danger',
                          0,
                          'two-factor-elevation-confirm-disable'
                        ),
                      });
                      if (!confirmed) {
                        return;
                      }

                      disableMutation.mutate(undefined, {
                        onSuccess: () =>
                          notifications.success(
                            'Two-factor elevation disabled',
                            'Access tokens can no longer elevate themselves'
                          ),
                      });
                    }}
                    data-cy="two-factor-elevation-disable"
                  >
                    Disable
                  </Button>
                </>
              )}
            </div>

            <TextTip className="mt-3" color="blue">
              <p className="small mb-0">
                When an agent reports{' '}
                <code>
                  Access denied: the &quot;power&quot; access preset …
                </code>
                , send it a fresh 6-digit code. It calls{' '}
                <code>
                  POST /api/users/me/tokens/&#123;keyID&#125;/elevation
                </code>{' '}
                with{' '}
                <code>
                  &#123;&quot;code&quot;:&quot;123456&quot;,&quot;duration&quot;:&quot;30m&quot;&#125;
                </code>{' '}
                and repeats the request. Each code works once and stays valid
                for about 90 seconds; five wrong codes lock the token for an
                hour.
              </p>
            </TextTip>

            {setupOpen && (
              <TwoFactorElevationSetupModal
                onClose={() => setSetupOpen(false)}
              />
            )}
          </WidgetBody>
        </Widget>
      </div>
    </div>
  );
}
