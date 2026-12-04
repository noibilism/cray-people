'use client';

import { useState } from 'react';
import { Avatar } from '@/components/ui/Avatar';
import { Chip } from '@/components/ui/Chip';
import { Drawer } from '@/components/ui/Modal';
import { Icon } from '@/components/ui/Icon';
import { Skeleton } from '@/components/ui/Skeleton';
import { cn } from '@/lib/cn';
import { formatDate } from '@/lib/format';
import { usePerson } from '@/features/directory/hooks';
import type { DirectoryPerson } from '@/features/directory/schemas';
import { OrgChart } from './OrgChart';

function Row({
  icon,
  label,
  children,
}: {
  icon: Parameters<typeof Icon>[0]['name'];
  label: string;
  children: React.ReactNode;
}) {
  return (
    <div className="flex items-start gap-3 py-2.5">
      <Icon name={icon} size={16} className="mt-0.5 flex-none text-royal" />
      <div className="min-w-0">
        <p className="text-xs font-semibold text-muted">{label}</p>
        <div className="break-words text-sm font-semibold">{children}</div>
      </div>
    </div>
  );
}

/** Public-field profile card with an org chart tab. */
export function PersonDrawer({
  personId,
  seed,
  onClose,
  onSelect,
}: {
  personId: string | null;
  seed?: DirectoryPerson;
  onClose: () => void;
  onSelect: (id: string) => void;
}) {
  const [tab, setTab] = useState<'profile' | 'org'>('profile');
  const detail = usePerson(personId);
  const base = detail.data ?? seed ?? null;
  const p: DirectoryPerson | null = base ? { ...(seed ?? {}), ...base } : null;
  const tabs = [
    { key: 'profile', label: 'Profile' },
    { key: 'org', label: 'Org chart' },
  ] as const;

  return (
    <Drawer
      open={Boolean(personId)}
      onClose={() => {
        setTab('profile');
        onClose();
      }}
      title={p?.name ?? 'Profile'}
      description={p?.title ?? undefined}
    >
      {p ? (
        <div data-testid="dialog-person" className="space-y-4">
          <div className="flex items-center gap-3.5">
            <Avatar name={p.name} src={p.avatar_url} size={64} />
            <div className="min-w-0">
              <p className="text-lg font-extrabold">{p.name}</p>
              <p className="text-sm text-muted">{[p.title, p.department_path ?? p.department].filter(Boolean).join(' · ')}</p>
              <div className="mt-1.5 flex flex-wrap gap-1.5">
                {p.entity ? <Chip kind="info">{p.entity}</Chip> : null}
                {p.location ? <Chip kind="neutral">{p.location}</Chip> : null}
              </div>
            </div>
          </div>

          <div role="tablist" aria-label="Person sections" className="flex gap-1.5 border-b border-line">
            {tabs.map((t) => (
              <button
                key={t.key}
                type="button"
                role="tab"
                id={`person-tab-${t.key}`}
                data-testid={t.key === 'org' ? 'tab-org-chart' : 'tab-person-profile'}
                aria-selected={tab === t.key}
                aria-controls={`person-panel-${t.key}`}
                onClick={() => setTab(t.key)}
                className={cn(
                  '-mb-px h-11 border-b-2 px-3.5 text-sm',
                  tab === t.key
                    ? 'border-royal font-extrabold'
                    : 'border-transparent font-semibold text-muted hover:text-navy',
                )}
              >
                {t.label}
              </button>
            ))}
          </div>

          {tab === 'profile' ? (
            <div
              role="tabpanel"
              id="person-panel-profile"
              aria-labelledby="person-tab-profile"
              className="divide-y divide-soft"
            >
              {detail.isLoading ? <Skeleton className="h-24" /> : null}
              {p.email ? (
                <Row icon="mail" label="Work email">
                  <a href={`mailto:${p.email}`} className="text-royal hover:underline">
                    {p.email}
                  </a>
                </Row>
              ) : null}
              {p.phone ? (
                <Row icon="phone" label="Phone">
                  <a href={`tel:${p.phone.replace(/\s/g, '')}`} className="text-royal hover:underline">
                    {p.phone}
                  </a>
                </Row>
              ) : null}
              {p.location ? (
                <Row icon="pin" label="Location">
                  {p.location}
                </Row>
              ) : null}
              {p.manager_name ? (
                <Row icon="user" label="Reports to">
                  {p.manager_name}
                </Row>
              ) : null}
              {p.start_date ? (
                <Row icon="cal" label="With the company since">
                  {formatDate(p.start_date)}
                </Row>
              ) : null}
              {p.bio ? (
                <Row icon="info" label="About">
                  <span className="whitespace-pre-wrap font-medium">{p.bio}</span>
                </Row>
              ) : null}
            </div>
          ) : (
            <div role="tabpanel" id="person-panel-org" aria-labelledby="person-tab-org">
              <OrgChart
                root={p.manager_id ?? p.id}
                highlightId={p.id}
                maxOpenDepth={2}
                onSelect={(id) => {
                  if (id !== p.id) onSelect(id);
                }}
              />
            </div>
          )}
        </div>
      ) : personId ? (
        <div data-testid="dialog-person">
          {detail.isError ? (
            <p role="alert" className="text-sm font-semibold text-bad">
              Could not load this profile.
            </p>
          ) : (
            <Skeleton className="h-32" />
          )}
        </div>
      ) : null}
    </Drawer>
  );
}
