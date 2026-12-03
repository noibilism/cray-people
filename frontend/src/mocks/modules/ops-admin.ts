import type { HttpHandler } from 'msw';
import { assetsHandlers } from './assets';
import { contentHandlers } from './content';
import { coursesHandlers } from './courses';
import { integrationsHandlers } from './integrations';
import { performanceHandlers } from './performance';
import { reportsHandlers } from './reports';
import { surveysHandlers } from './surveys';

/** Admin console part C: performance, courses, surveys, assets, policies and news, integrations, reports. */
export const opsAdminHandlers: HttpHandler[] = [
  ...performanceHandlers,
  ...coursesHandlers,
  ...surveysHandlers,
  ...assetsHandlers,
  ...contentHandlers,
  ...integrationsHandlers,
  ...reportsHandlers,
];
