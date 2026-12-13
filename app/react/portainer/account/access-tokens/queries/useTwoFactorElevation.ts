import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { withError, withInvalidate } from '@/react-tools/react-query';
import { useCurrentUser } from '@/react/hooks/useUser';
import axios, { parseAxiosError } from '@/portainer/services/axios/axios';

import {
  TwoFactorElevationConfirm,
  TwoFactorElevationSetup,
  TwoFactorElevationStatus,
} from '../types';

import { queryKeys } from './query-keys';

const statusUrl = '/users/me/totp';

export function useTwoFactorElevationStatus() {
  const { user } = useCurrentUser();

  return useQuery({
    queryKey: [...queryKeys.base(user.Id), 'totp'],
    queryFn: getStatus,
  });
}

export function useSetupTwoFactorElevationMutation() {
  return useMutation({
    mutationFn: (secret?: string) => setup(secret),
    ...withError('Unable to start two-factor elevation setup'),
  });
}

export function useConfirmTwoFactorElevationMutation() {
  const { user } = useCurrentUser();
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({ secret, code }: { secret: string; code: string }) =>
      confirm(secret, code),
    ...withError('Unable to enable two-factor elevation'),
    ...withInvalidate(queryClient, [[...queryKeys.base(user.Id), 'totp']]),
  });
}

export function useDisableTwoFactorElevationMutation() {
  const { user } = useCurrentUser();
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: disable,
    ...withError('Unable to disable two-factor elevation'),
    ...withInvalidate(queryClient, [[...queryKeys.base(user.Id), 'totp']]),
  });
}

async function getStatus() {
  try {
    const { data } = await axios.get<TwoFactorElevationStatus>(statusUrl);
    return data;
  } catch (e) {
    throw parseAxiosError(
      e as Error,
      'Unable to get two-factor elevation status'
    );
  }
}

async function setup(secret?: string) {
  try {
    const { data } = await axios.post<TwoFactorElevationSetup>(
      `${statusUrl}/setup`,
      { secret: secret || '' }
    );
    return data;
  } catch (e) {
    throw parseAxiosError(
      e as Error,
      'Unable to start two-factor elevation setup'
    );
  }
}

async function confirm(secret: string, code: string) {
  try {
    const { data } = await axios.post<TwoFactorElevationConfirm>(
      `${statusUrl}/confirm`,
      { secret, code }
    );
    return data;
  } catch (e) {
    throw parseAxiosError(e as Error, 'Unable to enable two-factor elevation');
  }
}

async function disable() {
  try {
    await axios.delete(statusUrl);
  } catch (e) {
    throw parseAxiosError(e as Error, 'Unable to disable two-factor elevation');
  }
}
