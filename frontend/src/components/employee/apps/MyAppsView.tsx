'use client';

import { useEffect, useState } from 'react';
import { Button, Card, Chip, EmptyState, Input, PageHeader, Progress, useToast } from '@/components/ui';
import { Async } from '@/components/employee/selfservice/Async';
import { FormDialog } from '@/components/employee/selfservice/Dialogs';
import { SField, errProps } from '@/components/employee/selfservice/SField';
import { errorMessage, isApiError } from '@/lib/errors';
import { formatDate } from '@/lib/format';
import { useLinkMyApp, useMyApps } from '@/features/app-linking/hooks';
import {
  STATE_CHIP,
  canLink,
  handleFormSchema,
  isConnected,
  type MyApp,
} from '@/features/app-linking/schemas';

export function appError(e: unknown, appName: string): string {
  if (isApiError(e) && e.code === 'account_not_found')
    return `We could not find an account for your work email in ${appName}. Ask HR or IT to check it.`;
  if (isApiError(e) && e.code === 'app_not_connected')
    return `${appName} is not connected for your company yet. Try again later.`;
  if (isApiError(e) && e.code === 'app_unavailable')
    return `${appName} could not be reached. Try again in a few minutes.`;
  return errorMessage(e);
}

export function MyAppsView() {
  const q = useMyApps();
  const link = useLinkMyApp();
  const toast = useToast();
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState<string | null>(null);
  const [handleFor, setHandleFor] = useState<MyApp | null>(null);

  const linkByEmail = (app: MyApp) => {
    setBusy(app.provider);
    setErrors((x) => ({ ...x, [app.provider]: '' }));
    link.mutate(
      { provider: app.provider },
      {
        onSuccess: (r) =>
          toast.success(`${app.name} linked`, r.externalId ? `Account: ${r.externalId}` : undefined),
        onError: (e) => setErrors((x) => ({ ...x, [app.provider]: appError(e, app.name) })),
        onSettled: () => setBusy(null),
      },
    );
  };

  return (
    <div data-testid="page-apps" className="space-y-5">
      <PageHeader
        title="My apps"
        description="Connect the work accounts you already have so Happy People can manage your access."
      />
      <Async query={q} rows={4}>
        {(rows) => {
          const apps = rows.filter((a) => a.available);
          const done = apps.filter(isConnected).length;
          if (apps.length === 0)
            return (
              <Card>
                <EmptyState
                  icon="link"
                  title="No apps to connect yet"
                  description="When your company connects an app, it shows up here."
                />
              </Card>
            );
          return (
            <>
              <Card>
                <p data-testid="apps-progress" className="text-sm font-bold">
                  {done} of {apps.length} connected
                </p>
                <Progress value={done} max={apps.length} label="Apps connected" className="mt-2" />
              </Card>
              <ul data-testid="list-apps" aria-label="Your apps" className="grid gap-4 md:grid-cols-2">
                {apps.map((a) => {
                  const chip = STATE_CHIP[a.state];
                  const err = errors[a.provider];
                  return (
                    <li
                      key={a.provider}
                      data-testid="row-apps"
                      data-provider={a.provider}
                      className="rounded-card border border-line bg-white p-5 shadow-card"
                    >
                      <div className="flex items-start justify-between gap-3">
                        <div className="min-w-0">
                          <h2 className="break-words text-base font-extrabold">{a.name}</h2>
                          <p className="text-[13px] text-muted" data-testid="app-account">
                            {a.externalId
                              ? `Account: ${a.externalId}${a.linkedAt ? `, linked ${formatDate(a.linkedAt)}` : ''}`
                              : a.mode === 'email'
                                ? 'Links with your work email'
                                : 'Links with your username'}
                          </p>
                        </div>
                        <span data-testid="status-app">
                          <Chip kind={chip.kind}>{chip.label}</Chip>
                        </span>
                      </div>
                      {a.state === 'pending' ? (
                        <p className="mt-3 text-[13px] text-muted">
                          HR will confirm this username, usually within a day. If it is wrong, ask HR to
                          reject it so you can send the right one.
                        </p>
                      ) : null}
                      {a.state === 'suspended' ? (
                        <p className="mt-3 text-[13px] text-muted">
                          This account is suspended. Contact IT to restore it.
                        </p>
                      ) : null}
                      {err ? (
                        <p
                          role="alert"
                          data-testid="error-link"
                          className="mt-3 rounded-ctl bg-bad-bg px-3 py-2 text-[13px] font-semibold text-bad"
                        >
                          {err}
                        </p>
                      ) : null}
                      {canLink(a) ? (
                        <div className="mt-4">
                          <Button
                            size="sm"
                            data-testid="btn-link"
                            aria-label={`Link ${a.name}`}
                            loading={busy === a.provider}
                            onClick={() => (a.mode === 'handle' ? setHandleFor(a) : linkByEmail(a))}
                          >
                            Link
                          </Button>
                        </div>
                      ) : null}
                    </li>
                  );
                })}
              </ul>
            </>
          );
        }}
      </Async>
      <HandleDialog app={handleFor} onClose={() => setHandleFor(null)} />
    </div>
  );
}

function HandleDialog({ app, onClose }: { app: MyApp | null; onClose: () => void }) {
  const link = useLinkMyApp();
  const toast = useToast();
  const [handle, setHandle] = useState('');
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);
  useEffect(() => {
    if (app) {
      setHandle('');
      setErrors({});
      setFormError(null);
    }
  }, [app]);
  return (
    <FormDialog
      name="link-handle"
      open={app !== null}
      title={`Link ${app?.name ?? ''}`}
      description="Enter your username. HR will confirm it before it shows as connected."
      onClose={onClose}
      submitLabel="Send for confirmation"
      loading={link.isPending}
      error={formError}
      onSubmit={() => {
        if (!app) return;
        const p = handleFormSchema.safeParse({ handle });
        if (!p.success) {
          setErrors({ handle: p.error.issues[0]?.message ?? 'Enter your username' });
          return;
        }
        setErrors({});
        link.mutate(
          { provider: app.provider, handle: p.data.handle },
          {
            onSuccess: () => {
              toast.success('Sent to HR', `${app.name} will show as connected once HR confirms it.`);
              onClose();
            },
            onError: (e) => {
              if (isApiError(e) && e.isValidation && e.fieldErrors.handle)
                setErrors({ handle: e.fieldErrors.handle });
              else setFormError(appError(e, app.name));
            },
          },
        );
      }}
    >
      <SField
        name="handle"
        label="Username"
        required
        error={errors.handle}
        hint="For example the name in your profile address."
      >
        <Input
          data-testid="field-handle"
          value={handle}
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          onChange={(e) => setHandle(e.target.value)}
          {...errProps('handle', errors.handle)}
        />
      </SField>
    </FormDialog>
  );
}
