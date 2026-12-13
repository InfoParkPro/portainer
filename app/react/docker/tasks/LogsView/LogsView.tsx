import { useCurrentStateAndParams } from '@uirouter/react';

import { DockerLogsView } from '@/react/docker/logs';
import { buildDockerProxyUrl } from '@/react/docker/proxy/queries/buildDockerProxyUrl';
import { useService } from '@/react/docker/services/queries/useService';
import { useTask } from '@/react/docker/tasks/queries/useTask';

export function LogsView() {
  const {
    params: { endpointId: environmentId, id: taskId },
  } = useCurrentStateAndParams();

  const taskQuery = useTask(environmentId, taskId);
  const serviceQuery = useService(
    environmentId,
    taskQuery.data?.ServiceID ?? ''
  );

  if (!taskQuery.data || taskQuery.isLoading || !serviceQuery.data) {
    return null;
  }

  const task = taskQuery.data;
  const service = serviceQuery.data;
  const serviceRef = service.ID ?? task.ServiceID;
  const serviceName = service.Spec?.Name ?? serviceRef;

  return (
    <DockerLogsView
      title="Task details"
      breadcrumbs={[
        { label: 'Services', link: 'docker.services' },
        {
          label: serviceName,
          link: 'docker.services.service',
          linkParams: { id: serviceRef },
        },
        {
          label: task.ID ?? taskId,
          link: 'docker.tasks.task',
          linkParams: { id: task.ID ?? taskId },
        },
        'Logs',
      ]}
      resourceName={task.ID ?? taskId}
      url={buildDockerProxyUrl(environmentId, 'tasks', taskId, 'logs')}
      tty={!!task.Spec?.ContainerSpec?.TTY}
      enabled
      disabledMessage="Logging is disabled for this task."
    />
  );
}
