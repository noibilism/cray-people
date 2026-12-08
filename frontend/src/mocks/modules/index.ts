import type { HttpHandler } from 'msw';
import { adminBenefitsHandlers } from './admin-benefits';
import { adminExpenseHandlers } from './admin-expenses';
import { adminPayrollHandlers } from './admin-payroll';
import { recruitmentHandlers } from './admin-recruitment';
import { workflowSupportHandlers } from './workflow-support';

import { selfServiceHandlers } from './selfservice';
import { directoryHandlers } from './directory';
import { intranetHandlers } from './intranet';
import { onboardingHandlers } from './onboarding';
import { policyHandlers } from './policies';
import { profileHandlers } from './profile';
import { adminCoreHandlers } from './admin-core';
import { opsAdminHandlers } from './ops-admin';
import { appLinkingHandlers } from './app-linking';
import { careerHandlers } from './career';

/**
 * Page agents: add one file per module here (e.g. payroll.ts exporting `payrollHandlers`)
 * and spread it below. Keep each file in its own module to avoid merge conflicts.
 */
export const moduleHandlers: HttpHandler[] = [
  ...selfServiceHandlers,
  ...intranetHandlers,
  ...directoryHandlers,
  ...policyHandlers,
  ...profileHandlers,
  ...onboardingHandlers,
  ...adminCoreHandlers,
  // admin workflow (payroll, benefits, expenses, recruitment + public careers); support lookups last so owners win
  ...adminPayrollHandlers, ...adminBenefitsHandlers, ...adminExpenseHandlers, ...recruitmentHandlers, ...workflowSupportHandlers,
  // admin console part C (performance, courses, surveys, assets, policies, news, integrations, reports); last so other owners win
  ...opsAdminHandlers,
  // account linking (Happy People): employee My apps, admin coverage and person accounts
  ...appLinkingHandlers,
  // career and growth (Happy People): ladders, mapping, development plans, manager view
  ...careerHandlers,
];
