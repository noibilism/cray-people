'use client';

import { useMemo, useState } from 'react';
import { Button } from '@/components/ui/Button';
import { Chip } from '@/components/ui/Chip';
import { Card, PageHeader, Panel } from '@/components/ui/Card';
import { FilterBar, SearchInput } from '@/components/ui/FilterBar';
import { Select } from '@/components/ui/Form';
import { Kpi, KpiGrid } from '@/components/ui/Kpi';
import { Progress } from '@/components/ui/Progress';
import { Table, TBody, THead, Td, Th, Tr } from '@/components/ui/Table';
import { useSession } from '@/lib/auth/context';
import { formatDate, formatMoney, formatNumber } from '@/lib/format';
import {
  useEnrolments,
  useOpenEnrolment,
  usePlans,
  usePremiums,
  useProviders,
} from '@/features/admin-benefits/hooks';
import { enrolmentStatus, type BenefitPlan } from '@/features/admin-benefits/schemas';
import { downloadBlob, toCsv } from '@/features/workflow/util';
import { useDebouncedValue, useDefaultCurrency } from '@/features/workflow/hooks';
import { QueryState } from '@/components/admin/workflow/QueryState';
import { StatusChip } from '@/components/admin/workflow/StatusChip';
import { TabBar, TabPanel } from '@/components/admin/workflow/TabBar';
import { OpenEnrolmentDialog, PlanDialog, ProviderDialog } from './BenefitDialogs';

type Dlg = null | 'plan' | 'provider' | 'open';

export function BenefitsView() {
  const { can } = useSession();
  const manage = can('benefits:manage');
  const [tab, setTab] = useState('plans');
  const [dlg, setDlg] = useState<Dlg>(null);
  const [editing, setEditing] = useState<BenefitPlan | null>(null);

  const plans = usePlans();
  const providers = useProviders();
  const premiums = usePremiums();
  const openEnrol = useOpenEnrolment();
  const [q, setQ] = useState('');
  const [planFilter, setPlanFilter] = useState('');
  const [statusFilter, setStatusFilter] = useState('');
  const dq = useDebouncedValue(q, 300);
  const enrolments = useEnrolments({ q: dq, plan: planFilter, status: statusFilter });
  const allEnrolments = useEnrolments({});

  const planRows = plans.data?.data ?? [];
  const providerRows = providers.data?.data ?? [];
  const enrolRows = enrolments.data?.data ?? [];
  const cur = useDefaultCurrency(planRows[0]?.currency);
  const totals = useMemo(() => {
    const rows = allEnrolments.data?.data ?? [];
    return {
      enrolled: allEnrolments.data?.page.total ?? rows.length,
      dependants: rows.reduce((a, r) => a + (r.dependants_count ?? 0), 0),
      needDocs: rows.filter((r) => (r.documents_missing ?? 0) > 0).length,
    };
  }, [allEnrolments.data]);
  const summary = premiums.data?.summary;
  const monthly =
    summary?.total_minor ??
    (premiums.data ? premiums.data.data.reduce((a, r) => a + (r.total_minor ?? 0), 0) : null);
  const employer =
    summary?.employer_minor ??
    (premiums.data ? premiums.data.data.reduce((a, r) => a + (r.employer_total_minor ?? 0), 0) : null);

  const exportCsv = () => {
    const rows = [
      ['Employee', 'Department', 'Plan', 'Provider', 'Dependants', 'Status', 'Effective'],
      ...enrolRows.map((r) => [
        r.employee_name,
        r.department_path ?? r.department,
        r.plan_name,
        r.provider_name,
        r.dependants_count,
        enrolmentStatus(r.status).label,
        r.effective_date,
      ]),
    ];
    downloadBlob(new Blob([toCsv(rows)], { type: 'text/csv' }), 'benefit-enrolments.csv');
  };

  const open = openEnrol.data;

  return (
    <div data-testid="page-admin-benefits" className="space-y-5">
      <PageHeader
        title="Benefits and HMO"
        description="Plans, providers, enrolment and premiums."
        actions={
          <>
            <Button
              variant="outline"
              icon="dl"
              onClick={exportCsv}
              disabled={enrolRows.length === 0}
              data-testid="btn-export-enrolment"
            >
              Export enrolment
            </Button>
            {manage ? (
              <Button
                variant="accent"
                icon="plus"
                data-testid="btn-open-enrolment"
                onClick={() => setDlg('open')}
              >
                Start open enrolment
              </Button>
            ) : null}
          </>
        }
      />

      <KpiGrid>
        <Kpi
          label="Enrolled"
          value={allEnrolments.isLoading ? '-' : formatNumber(totals.enrolled)}
          sub="employees on a plan"
        />
        <Kpi
          label="Dependants"
          value={allEnrolments.isLoading ? '-' : formatNumber(totals.dependants)}
          sub={`${totals.needDocs} need documents`}
        />
        <div data-testid="kpi-premium" className="min-w-0 [&>*]:h-full">
          <Kpi
            label="Monthly premium"
            value={monthly === null ? '-' : formatMoney(monthly, summary?.currency ?? cur)}
            sub={employer === null ? undefined : `Company ${formatMoney(employer, summary?.currency ?? cur)}`}
          />
        </div>
        <Kpi
          label="Providers"
          value={providers.isLoading ? '-' : formatNumber(providerRows.length)}
          sub={
            providerRows
              .map((p) => p.name)
              .slice(0, 3)
              .join(', ') || undefined
          }
        />
      </KpiGrid>

      <TabBar
        label="Benefit sections"
        active={tab}
        onChange={setTab}
        tabs={[
          { id: 'plans', label: 'Plans' },
          { id: 'providers', label: 'Providers' },
          { id: 'enrolments', label: 'Enrolments' },
          { id: 'premiums', label: 'Premiums' },
        ]}
      />

      <TabPanel id="plans" active={tab}>
        <div className="grid items-start gap-5 xl:grid-cols-[minmax(0,1fr)_340px]">
          <Panel
            title="HMO providers and plans"
            actions={
              manage ? (
                <Button
                  size="sm"
                  icon="plus"
                  data-testid="btn-add-plan"
                  onClick={() => {
                    setEditing(null);
                    setDlg('plan');
                  }}
                >
                  Add plan
                </Button>
              ) : null
            }
          >
            <QueryState
              query={plans}
              isEmpty={planRows.length === 0}
              empty={{ title: 'No plans yet', description: 'Add a provider, then a plan.' }}
            >
              <div data-testid="list-plans">
                <Table caption="Benefit plans" minWidth={680}>
                  <THead>
                    <tr>
                      <Th>Plan</Th>
                      <Th>Provider</Th>
                      <Th align="right">Enrolled</Th>
                      <Th align="right">Employee pays</Th>
                      <Th align="right">Company pays</Th>
                      <Th>Status</Th>
                      {manage ? <Th>Actions</Th> : null}
                    </tr>
                  </THead>
                  <TBody>
                    {planRows.map((p) => (
                      <Tr key={p.id} data-testid="row-plans">
                        <Td className="font-bold">{p.name}</Td>
                        <Td>{p.provider_name ?? '-'}</Td>
                        <Td align="right">{formatNumber(p.enrolled_count ?? 0)}</Td>
                        <Td align="right">{formatMoney(p.premium_minor, p.currency ?? cur)}</Td>
                        <Td align="right">{formatMoney(p.employer_premium_minor, p.currency ?? cur)}</Td>
                        <Td>
                          <Chip kind={p.active === false ? 'neutral' : 'good'}>
                            {p.active === false ? 'Closed' : 'Open'}
                          </Chip>
                        </Td>
                        {manage ? (
                          <Td>
                            <Button
                              size="sm"
                              variant="ghost"
                              data-testid="btn-edit"
                              aria-label={`Edit ${p.name}`}
                              onClick={() => {
                                setEditing(p);
                                setDlg('plan');
                              }}
                            >
                              Edit
                            </Button>
                          </Td>
                        ) : null}
                      </Tr>
                    ))}
                  </TBody>
                </Table>
              </div>
            </QueryState>
          </Panel>
          <Card data-testid="open-enrolment-card">
            <h2 className="text-[17px] font-extrabold tracking-tight">
              {open ? open.name : 'Open enrolment'}
            </h2>
            {open ? (
              <div className="mt-3 space-y-4">
                <p className="text-[13px] text-muted">
                  {open.opens_on ? `Opened ${formatDate(open.opens_on)}. ` : ''}Closes{' '}
                  {formatDate(open.closes_on)}
                </p>
                <div>
                  <div className="mb-1 flex justify-between text-[13px] font-bold">
                    <span>Enrolled or confirmed</span>
                    <span>{open.enrolled_pct ?? 0}%</span>
                  </div>
                  <Progress value={open.enrolled_pct ?? 0} label="Enrolled or confirmed" />
                </div>
                <div>
                  <div className="mb-1 flex justify-between text-[13px] font-bold">
                    <span>Dependants verified</span>
                    <span>{open.dependants_verified_pct ?? 0}%</span>
                  </div>
                  <Progress
                    value={open.dependants_verified_pct ?? 0}
                    label="Dependants verified"
                    color="#6F9AD6"
                  />
                </div>
                {open.not_chosen_count ? (
                  <p className="text-[13px] text-muted">
                    {open.not_chosen_count} people have not chosen a plan. Their current plan rolls over.
                  </p>
                ) : null}
              </div>
            ) : (
              <p className="mt-2 text-sm text-muted">
                {openEnrol.isLoading
                  ? 'Checking...'
                  : 'No open enrolment is running. Start one to let employees change plans.'}
              </p>
            )}
          </Card>
        </div>
      </TabPanel>

      <TabPanel id="providers" active={tab}>
        <Panel
          title="Providers"
          actions={
            manage ? (
              <Button size="sm" icon="plus" data-testid="btn-add-provider" onClick={() => setDlg('provider')}>
                Add provider
              </Button>
            ) : null
          }
        >
          <QueryState
            query={providers}
            isEmpty={providerRows.length === 0}
            empty={{ title: 'No providers yet' }}
          >
            <div data-testid="list-providers">
              <Table caption="Benefit providers" minWidth={600}>
                <THead>
                  <tr>
                    <Th>Provider</Th>
                    <Th>Type</Th>
                    <Th>Contact</Th>
                    <Th align="right">Plans</Th>
                    <Th align="right">Enrolled</Th>
                  </tr>
                </THead>
                <TBody>
                  {providerRows.map((p) => (
                    <Tr key={p.id} data-testid="row-providers">
                      <Td className="font-bold">{p.name}</Td>
                      <Td>{p.type ? p.type.toUpperCase() : '-'}</Td>
                      <Td>{[p.contact_email, p.phone].filter(Boolean).join(' · ') || '-'}</Td>
                      <Td align="right">{p.plans_count ?? '-'}</Td>
                      <Td align="right">{p.enrolled_count ?? '-'}</Td>
                    </Tr>
                  ))}
                </TBody>
              </Table>
            </div>
          </QueryState>
        </Panel>
      </TabPanel>

      <TabPanel id="enrolments" active={tab}>
        <Panel title="Enrolments">
          <FilterBar className="mb-4">
            <SearchInput value={q} onChange={setQ} placeholder="Search employees" label="Search enrolments" />
            <Select
              aria-label="Plan"
              data-testid="filter-plan"
              className="w-48"
              value={planFilter}
              onChange={(e) => setPlanFilter(e.target.value)}
            >
              <option value="">All plans</option>
              {planRows.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                </option>
              ))}
            </Select>
            <Select
              aria-label="Status"
              data-testid="filter-status"
              className="w-44"
              value={statusFilter}
              onChange={(e) => setStatusFilter(e.target.value)}
            >
              <option value="">All statuses</option>
              <option value="enrolled">Enrolled</option>
              <option value="pending">Pending</option>
              <option value="needs_documents">Needs documents</option>
              <option value="waived">Waived</option>
            </Select>
          </FilterBar>
          <QueryState
            query={enrolments}
            isEmpty={enrolRows.length === 0}
            empty={{ title: 'No enrolments match' }}
          >
            <div data-testid="list-enrolments">
              <Table caption="Benefit enrolments" minWidth={720}>
                <THead>
                  <tr>
                    <Th>Employee</Th>
                    <Th>Plan</Th>
                    <Th>Provider</Th>
                    <Th align="right">Dependants</Th>
                    <Th>Effective</Th>
                    <Th>Status</Th>
                  </tr>
                </THead>
                <TBody>
                  {enrolRows.map((r) => {
                    const st = enrolmentStatus(r.status);
                    return (
                      <Tr key={r.id} data-testid="row-enrolments">
                        <Td>
                          <p className="font-bold">{r.employee_name}</p>
                          {r.department_path || r.department ? <p className="text-xs text-muted">{r.department_path || r.department}</p> : null}
                        </Td>
                        <Td>{r.plan_name ?? '-'}</Td>
                        <Td>{r.provider_name ?? '-'}</Td>
                        <Td align="right">{r.dependants_count ?? 0}</Td>
                        <Td>{formatDate(r.effective_date)}</Td>
                        <Td>
                          <StatusChip thing="enrolment" kind={st.kind} label={st.label} />
                        </Td>
                      </Tr>
                    );
                  })}
                </TBody>
              </Table>
            </div>
          </QueryState>
        </Panel>
      </TabPanel>

      <TabPanel id="premiums" active={tab}>
        <Panel
          title="Monthly premiums"
          description={
            summary?.period
              ? `For ${summary.period}`
              : 'Cost by plan, split between employees and the company.'
          }
        >
          <QueryState
            query={premiums}
            isEmpty={(premiums.data?.data.length ?? 0) === 0}
            empty={{ title: 'No premiums yet' }}
          >
            <div data-testid="list-premiums">
              <Table caption="Premiums by plan" minWidth={680}>
                <THead>
                  <tr>
                    <Th>Plan</Th>
                    <Th>Provider</Th>
                    <Th align="right">Enrolled</Th>
                    <Th align="right">Employees pay</Th>
                    <Th align="right">Company pays</Th>
                    <Th align="right">Total</Th>
                  </tr>
                </THead>
                <TBody>
                  {(premiums.data?.data ?? []).map((r) => (
                    <Tr key={`${r.provider_name}-${r.plan_name}`} data-testid="row-premiums">
                      <Td className="font-bold">{r.plan_name}</Td>
                      <Td>{r.provider_name ?? '-'}</Td>
                      <Td align="right">{r.enrolled_count ?? 0}</Td>
                      <Td align="right">{formatMoney(r.employee_total_minor, r.currency ?? cur)}</Td>
                      <Td align="right">{formatMoney(r.employer_total_minor, r.currency ?? cur)}</Td>
                      <Td align="right" className="font-extrabold">
                        {formatMoney(r.total_minor, r.currency ?? cur)}
                      </Td>
                    </Tr>
                  ))}
                </TBody>
              </Table>
            </div>
          </QueryState>
        </Panel>
      </TabPanel>

      <PlanDialog
        open={dlg === 'plan'}
        onClose={() => setDlg(null)}
        plan={editing}
        currencyHint={planRows[0]?.currency}
      />
      <ProviderDialog open={dlg === 'provider'} onClose={() => setDlg(null)} />
      <OpenEnrolmentDialog open={dlg === 'open'} onClose={() => setDlg(null)} />
    </div>
  );
}
