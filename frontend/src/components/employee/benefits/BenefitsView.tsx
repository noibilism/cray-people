'use client';

import { useEffect, useState } from 'react';
import {
  Button,
  Card,
  Checkbox,
  Chip,
  EmptyState,
  Icon,
  Input,
  PageHeader,
  Panel,
  Select,
  Stepper,
  useToast,
} from '@/components/ui';
import { Async } from '@/components/employee/selfservice/Async';
import { ConfirmDialog, FormDialog } from '@/components/employee/selfservice/Dialogs';
import { SField, errProps } from '@/components/employee/selfservice/SField';
import { isApiError, errorMessage } from '@/lib/errors';
import { formatDate, formatMoney, formatNumber } from '@/lib/format';
import {
  useAddDependant,
  useBenefits,
  useDependants,
  useEnrol,
  useRemoveDependant,
} from '@/features/benefits/hooks';
import {
  ENROL_STATUS,
  RELATIONSHIPS,
  dependantFormSchema,
  type BenefitPlan,
  type BenefitsData,
  type Dependant,
} from '@/features/benefits/schemas';

const age = (dob: string | null): string => {
  if (!dob) return '';
  const y = new Date().getUTCFullYear() - Number(dob.slice(0, 4));
  return y < 1 ? 'Under 1' : `Age ${y}`;
};

export function BenefitsView() {
  const q = useBenefits();
  const deps = useDependants();
  const [planToEnrol, setPlanToEnrol] = useState<BenefitPlan | null>(null);
  const [addOpen, setAddOpen] = useState(false);

  return (
    <div data-testid="page-benefits" className="space-y-5">
      <PageHeader title="Benefits and HMO" description="Your health plan, dependants and what it costs." />
      <Async query={q} rows={4}>
        {(b) => (
          <>
            <Status b={b} />
            <div className="grid gap-5 lg:grid-cols-[1fr_340px]">
              <div className="min-w-0 space-y-5">
                <Panel title="Choose a plan" description="Pick the cover that fits your family.">
                  {b.plans.length === 0 ? (
                    <EmptyState
                      icon="heart"
                      title="No plans are open to you"
                      description="HR has not published a health plan for your entity yet."
                    />
                  ) : (
                    <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
                      {b.plans.map((p) => (
                        <PlanCard
                          key={p.id}
                          plan={p}
                          current={b.enrolment?.planId === p.id}
                          onEnrol={() => setPlanToEnrol(p)}
                        />
                      ))}
                    </div>
                  )}
                </Panel>
                <Dependants
                  query={deps}
                  max={b.plans.find((p) => p.id === b.enrolment?.planId)?.maxDependants ?? null}
                  onAdd={() => setAddOpen(true)}
                />
              </div>
              <div className="min-w-0 space-y-5">
                <CostPanel b={b} />
                <Card>
                  <div className="flex gap-3">
                    <Icon name="shield" className="mt-0.5 flex-none text-royal" />
                    <div>
                      <h2 className="text-sm font-extrabold">Your medical details stay with the provider</h2>
                      <p className="mt-1 text-[13px] text-muted">
                        Happy People keeps your plan, your dependants and the cost. It never stores claims,
                        diagnoses or treatment.
                      </p>
                    </div>
                  </div>
                </Card>
                {b.other.length > 0 ? (
                  <Panel title="Other benefits">
                    <ul className="divide-y divide-soft">
                      {b.other.map((o) => (
                        <li key={o.name} className="flex items-center justify-between gap-3 py-2.5">
                          <div className="min-w-0">
                            <p className="text-sm font-bold">{o.name}</p>
                            {o.description ? <p className="text-xs text-muted">{o.description}</p> : null}
                          </div>
                          {o.status ? (
                            <Chip kind={/active|enrolled/i.test(o.status) ? 'good' : 'neutral'}>
                              {o.status}
                            </Chip>
                          ) : null}
                        </li>
                      ))}
                    </ul>
                  </Panel>
                ) : null}
              </div>
            </div>
            <EnrolDialog
              plan={planToEnrol}
              enrolment={b.enrolment}
              dependants={deps.data ?? []}
              effective={b.openEnrolment?.effectiveDate ?? null}
              onClose={() => setPlanToEnrol(null)}
            />
          </>
        )}
      </Async>
      <DependantDialog open={addOpen} onClose={() => setAddOpen(false)} />
    </div>
  );
}

function Status({ b }: { b: BenefitsData }) {
  const key = (b.enrolment?.status ?? 'not_enrolled').toLowerCase();
  const st = ENROL_STATUS[key] ?? { label: key.replace(/_/g, ' '), kind: 'info' as const };
  const step = !b.enrolment ? 0 : 3;
  const plan = b.plans.find((p) => p.id === b.enrolment?.planId);
  return (
    <Card>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="min-w-0">
          <p className="text-[13px] font-semibold text-muted">Your enrolment</p>
          <p className="text-lg font-extrabold">
            {b.enrolment ? (b.enrolment.planName ?? plan?.name ?? 'Health plan') : 'No plan yet'}
          </p>
          {b.enrolment?.effectiveDate ? (
            <p className="text-[13px] text-muted">Cover starts {formatDate(b.enrolment.effectiveDate)}</p>
          ) : null}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {b.openEnrolment?.open && b.openEnrolment.closesAt ? (
            <Chip kind="yellow">Open enrolment closes {formatDate(b.openEnrolment.closesAt)}</Chip>
          ) : null}
          <span data-testid="status-enrolment">
            <Chip kind={st.kind}>{st.label}</Chip>
          </span>
        </div>
      </div>
      <Stepper
        className="mt-4"
        steps={['Choose plan', 'Add dependants', 'Review cost', 'Confirm']}
        current={step}
      />
    </Card>
  );
}

function PlanCard({ plan, current, onEnrol }: { plan: BenefitPlan; current: boolean; onEnrol: () => void }) {
  return (
    <article
      data-testid="benefit-plan"
      aria-label={plan.name}
      className={`flex flex-col rounded-card border p-4 ${current ? 'border-royal bg-tint/50' : 'border-line bg-white'}`}
    >
      <div className="flex items-start justify-between gap-2">
        <h3 className="text-[15px] font-extrabold">{plan.name}</h3>
        {current ? (
          <Chip kind="good">Your plan</Chip>
        ) : plan.recommended ? (
          <Chip kind="yellow">Popular</Chip>
        ) : null}
      </div>
      {plan.provider ? <p className="text-xs text-muted">{plan.provider}</p> : null}
      <p className="mt-3 text-xs font-semibold text-muted">You pay per month</p>
      <p className="text-[24px] font-extrabold leading-tight tracking-tight">
        {formatMoney(plan.employee, plan.currency)}
      </p>
      <p className="text-[13px] text-muted">Company adds {formatMoney(plan.employer, plan.currency)}</p>
      {plan.features.length > 0 ? (
        <ul className="mt-2 space-y-1 text-xs text-muted">
          {plan.features.slice(0, 3).map((f) => (
            <li key={f}>{f}</li>
          ))}
        </ul>
      ) : null}
      <div className="mt-auto pt-4">
        <Button
          className="w-full"
          variant={current ? 'outline' : 'primary'}
          data-testid="btn-enrol"
          onClick={onEnrol}
        >
          {current ? 'Update cover' : 'Enrol'}
        </Button>
      </div>
    </article>
  );
}

function CostPanel({ b }: { b: BenefitsData }) {
  const plan = b.plans.find((p) => p.id === b.enrolment?.planId);
  return (
    <Panel title="Monthly cost">
      {plan ? (
        <dl className="space-y-2 text-sm">
          <div className="flex justify-between">
            <dt className="text-muted">Your share, {plan.name}</dt>
            <dd className="font-extrabold tabular-nums">{formatMoney(plan.employee, plan.currency)}</dd>
          </div>
          <div className="flex justify-between">
            <dt className="text-muted">Company contribution</dt>
            <dd className="font-extrabold tabular-nums">{formatMoney(plan.employer, plan.currency)}</dd>
          </div>
          <div className="flex justify-between border-t border-soft pt-2">
            <dt className="font-bold">Total premium</dt>
            <dd className="font-extrabold tabular-nums">
              {formatMoney(plan.employee + plan.employer, plan.currency)}
            </dd>
          </div>
          <p className="pt-1 text-xs text-muted">Your share comes off your pay each month.</p>
        </dl>
      ) : (
        <p className="text-sm text-muted">Pick a plan to see what it costs you each month.</p>
      )}
    </Panel>
  );
}

function Dependants({
  query,
  max,
  onAdd,
}: {
  query: ReturnType<typeof useDependants>;
  max: number | null;
  onAdd: () => void;
}) {
  const toast = useToast();
  const remove = useRemoveDependant();
  const [target, setTarget] = useState<Dependant | null>(null);
  return (
    <Panel
      title="Dependants"
      description={
        max !== null && query.data
          ? `${query.data.length} of ${formatNumber(max)} allowed on your plan`
          : 'People covered under your plan'
      }
      actions={
        <Button size="sm" icon="plus" data-testid="btn-add-dependant" onClick={onAdd}>
          Add a dependant
        </Button>
      }
    >
      <Async query={query} rows={2}>
        {(rows) =>
          rows.length === 0 ? (
            <EmptyState
              icon="people"
              title="No dependants added"
              description="Add a spouse or children to cover them."
            />
          ) : (
            <ul data-testid="list-dependants" className="divide-y divide-soft">
              {rows.map((d) => (
                <li
                  key={d.id}
                  data-testid="row-dependants"
                  className="flex flex-wrap items-center justify-between gap-3 py-3"
                >
                  <div className="min-w-0">
                    <p className="text-sm font-bold">{d.name}</p>
                    <p className="text-[13px] capitalize text-muted">
                      {d.relationship}
                      {d.dob ? ` · ${age(d.dob)} · born ${formatDate(d.dob)}` : ''}
                    </p>
                  </div>
                  <div className="flex items-center gap-2">
                    {d.document_status ? (
                      <Chip kind={/verified|ok/i.test(d.document_status) ? 'good' : 'warn'}>
                        {d.document_status.replace(/_/g, ' ')}
                      </Chip>
                    ) : null}
                    <Button
                      size="sm"
                      variant="outline"
                      data-testid="btn-remove"
                      aria-label={`Remove ${d.name}`}
                      onClick={() => setTarget(d)}
                    >
                      Remove
                    </Button>
                  </div>
                </li>
              ))}
            </ul>
          )
        }
      </Async>
      <ConfirmDialog
        open={target !== null}
        title="Remove this dependant?"
        message={target ? `${target.name} will no longer be covered from the next cover period.` : ''}
        confirmLabel="Remove"
        danger
        loading={remove.isPending}
        onClose={() => setTarget(null)}
        onConfirm={() => {
          if (!target) return;
          remove.mutate(target.id, {
            onSuccess: () => {
              toast.success('Dependant removed');
              setTarget(null);
            },
            onError: (e) => toast.error('Could not remove', errorMessage(e)),
          });
        }}
      />
    </Panel>
  );
}

function DependantDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const toast = useToast();
  const add = useAddDependant();
  const [name, setName] = useState('');
  const [relationship, setRelationship] = useState('child');
  const [dob, setDob] = useState('');
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);
  useEffect(() => {
    if (open) {
      setName('');
      setRelationship('child');
      setDob('');
      setErrors({});
      setFormError(null);
    }
  }, [open]);
  return (
    <FormDialog
      name="dependant"
      open={open}
      title="Add a dependant"
      onClose={onClose}
      submitLabel="Add dependant"
      loading={add.isPending}
      error={formError}
      onSubmit={() => {
        const p = dependantFormSchema.safeParse({ name, relationship, dob });
        if (!p.success) {
          const out: Record<string, string> = {};
          for (const i of p.error.issues) out[String(i.path[0])] ??= i.message;
          setErrors(out);
          return;
        }
        setErrors({});
        add.mutate(p.data, {
          onSuccess: () => {
            toast.success('Dependant added');
            onClose();
          },
          onError: (e) => {
            if (isApiError(e)) setErrors(e.fieldErrors);
            setFormError(errorMessage(e));
          },
        });
      }}
    >
      <SField name="name" label="Full name" error={errors.name} required>
        <Input
          data-testid="field-name"
          value={name}
          onChange={(e) => setName(e.target.value)}
          autoComplete="off"
          {...errProps('name', errors.name)}
        />
      </SField>
      <div className="grid gap-4 sm:grid-cols-2">
        <SField name="relationship" label="Relationship" error={errors.relationship} required>
          <Select
            data-testid="field-relationship"
            value={relationship}
            onChange={(e) => setRelationship(e.target.value)}
            {...errProps('relationship', errors.relationship)}
          >
            {RELATIONSHIPS.map((r) => (
              <option key={r.value} value={r.value}>
                {r.label}
              </option>
            ))}
          </Select>
        </SField>
        <SField name="dob" label="Date of birth" error={errors.dob} required>
          <Input
            type="date"
            data-testid="field-dob"
            value={dob}
            onChange={(e) => setDob(e.target.value)}
            {...errProps('dob', errors.dob)}
          />
        </SField>
      </div>
    </FormDialog>
  );
}

function EnrolDialog({
  plan,
  enrolment,
  dependants,
  effective,
  onClose,
}: {
  plan: BenefitPlan | null;
  enrolment: BenefitsData['enrolment'];
  dependants: Dependant[];
  effective: string | null;
  onClose: () => void;
}) {
  const toast = useToast();
  const enrol = useEnrol();
  const [picked, setPicked] = useState<string[]>([]);
  const [formError, setFormError] = useState<string | null>(null);
  useEffect(() => {
    if (plan) {
      setPicked(enrolment?.planId === plan.id ? enrolment.dependantIds : dependants.map((d) => d.id));
      setFormError(null);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [plan?.id]);
  const over = plan?.maxDependants != null && picked.length > plan.maxDependants;
  return (
    <FormDialog
      name="enrol"
      open={plan !== null}
      title={plan ? `Enrol in ${plan.name}` : 'Enrol'}
      description={effective ? `Changes apply from ${formatDate(effective)}.` : undefined}
      onClose={onClose}
      submitLabel="Confirm enrolment"
      loading={enrol.isPending}
      error={formError ?? (over ? `This plan covers up to ${plan?.maxDependants} dependants.` : null)}
      submitDisabled={over}
      onSubmit={() => {
        if (!plan) return;
        setFormError(null);
        enrol.mutate(
          { plan_id: plan.id, dependant_ids: picked },
          {
            onSuccess: () => {
              toast.success('Enrolment submitted', `${plan.name} is on its way.`);
              onClose();
            },
            onError: (e) => setFormError(errorMessage(e)),
          },
        );
      }}
    >
      {plan ? (
        <>
          <fieldset>
            <legend className="mb-2 text-[13px] font-bold">Who is covered</legend>
            <p className="mb-2 text-sm text-muted">You are always covered.</p>
            {dependants.length === 0 ? (
              <p className="text-sm text-muted">No dependants added. You can add them on this page later.</p>
            ) : (
              <div className="space-y-2">
                {dependants.map((d) => (
                  <Checkbox
                    key={d.id}
                    label={`${d.name} (${d.relationship})`}
                    checked={picked.includes(d.id)}
                    onChange={(e) =>
                      setPicked((p) => (e.target.checked ? [...p, d.id] : p.filter((x) => x !== d.id)))
                    }
                  />
                ))}
              </div>
            )}
          </fieldset>
          <div className="rounded-xl bg-page p-4 text-sm" data-testid="premium" aria-live="polite">
            <p className="font-extrabold">You pay {formatMoney(plan.employee, plan.currency)} per month</p>
            <p className="text-muted">
              Company adds {formatMoney(plan.employer, plan.currency)}. Total premium{' '}
              {formatMoney(plan.employee + plan.employer, plan.currency)}.
            </p>
          </div>
        </>
      ) : null}
    </FormDialog>
  );
}
