import { useCurrentStateAndParams } from '@uirouter/react';

import { DockerLogsView } from '@/react/docker/logs';
import { buildUrl } from '@/react/docker/services/queries/build-url';
import { useService } from '@/react/docker/services/queries/useService';

export function LogsView() {
  const {
    params: { endpointId: environmentId, id: serviceId },
  } = useCurrentStateAndParams();

  const serviceQuery = useService(environmentId, serviceId);
  if (!serviceQuery.data || serviceQuery.isLoading) {
    return null;
  }

  const service = serviceQuery.data;
  const name = service.Spec?.Name ?? service.ID ?? serviceId;

  return (
    <DockerLogsView
      title="Service logs"
      breadcrumbs={[
        { label: 'Services', link: 'docker.services' },
        {
          label: name,
          link: 'docker.services.service',
          linkParams: { id: service.ID ?? serviceId },
        },
        'Logs',
      ]}
      resourceName={name}
      url={buildUrl(environmentId, serviceId, 'logs')}
      tty={!!service.Spec?.TaskTemplate?.ContainerSpec?.TTY}
      enabled
      disabledMessage="Logging is disabled for this service."
    />
  );
}
