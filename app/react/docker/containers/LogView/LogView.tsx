import { useCurrentStateAndParams } from '@uirouter/react';

import { trimContainerName } from '@/docker/filters/utils';
import { ContainerDetailsViewModel } from '@/docker/models/containerDetails';
import { buildDockerProxyUrl } from '@/react/docker/proxy/queries/buildDockerProxyUrl';
import { useContainer } from '@/react/docker/containers/queries/useContainer';
import { buildContainerLogsTextUrl, DockerLogsView } from '@/react/docker/logs';

import { Link } from '@@/Link';

export function LogView() {
  const {
    params: { endpointId: environmentId, id: containerId, nodeName },
  } = useCurrentStateAndParams();

  const containerQuery = useContainer(
    { environmentId, containerId, nodeName },
    {
      select: (c) => new ContainerDetailsViewModel(c),
    }
  );
  if (!containerQuery.data || containerQuery.isLoading) {
    return null;
  }

  const container = containerQuery.data;

  const logsEnabled =
    !!container.HostConfig?.LogConfig?.Type && // if a portion of the object path doesn't exist, logging is likely disabled
    container.HostConfig.LogConfig.Type !== 'none'; // if type === none logging is disabled

  const name = trimContainerName(container.Name);

  return (
    <DockerLogsView
      title="Container logs"
      breadcrumbs={[
        { label: 'Containers', link: 'docker.containers' },
        {
          label: name,
          link: 'docker.containers.container',
          linkParams: { id: container.Id },
        },
        'Logs',
      ]}
      resourceName={name}
      url={buildDockerProxyUrl(
        environmentId,
        'containers',
        containerId,
        'logs'
      )}
      tty={!!container.Config?.Tty}
      enabled={logsEnabled}
      nodeName={nodeName}
      fullLogUrl={(options) =>
        buildContainerLogsTextUrl(environmentId, containerId, options)
      }
      disabledMessage={
        <LogsDisabledMessage containerId={containerId} nodeName={nodeName} />
      }
    />
  );
}

function LogsDisabledMessage({
  containerId,
  nodeName,
}: {
  containerId: string;
  nodeName?: string;
}) {
  return (
    <>
      Logging is disabled for this container. If you want to re-enable logging,
      please{' '}
      <Link
        to="docker.containers.new"
        params={{ from: containerId, nodeName }}
        data-cy="redeploy-container-link"
      >
        redeploy your container
      </Link>{' '}
      and select a logging driver in the &quot;Command &amp; logging&quot;
      panel.
    </>
  );
}
