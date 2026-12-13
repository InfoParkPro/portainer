import angular from 'angular';

import { LogsView } from '@/react/docker/services/LogsView';
import { r2a } from '@/react-tools/react2angular';
import { withCurrentUser } from '@/react-tools/withCurrentUser';
import { withReactQuery } from '@/react-tools/withReactQuery';
import { withUIRouter } from '@/react-tools/withUIRouter';

export const servicesModule = angular
  .module('portainer.docker.react.views.services', [])
  .component(
    'serviceLogsView',
    r2a(withUIRouter(withReactQuery(withCurrentUser(LogsView))), [])
  ).name;
