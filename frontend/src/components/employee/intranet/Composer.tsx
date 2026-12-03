'use client';

import { useState, type FormEvent } from 'react';
import { Avatar } from '@/components/ui/Avatar';
import { Button } from '@/components/ui/Button';
import { FilterChip } from '@/components/ui/FilterBar';
import { useToast } from '@/components/ui/Toast';
import { errorMessage } from '@/lib/errors';
import { useCreatePost } from '@/features/intranet/hooks';

const KINDS = [
  { key: 'post', label: 'Update' },
  { key: 'kudos', label: 'Kudos' },
  { key: 'question', label: 'Question' },
] as const;

export function Composer({ name }: { name: string }) {
  const toast = useToast();
  const create = useCreatePost();
  const [kind, setKind] = useState<string>('post');
  const [body, setBody] = useState('');
  const [error, setError] = useState<string | null>(null);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    const text = body.trim();
    if (!text) {
      setError('Write something to share first.');
      return;
    }
    setError(null);
    try {
      await create.mutateAsync({ kind, body: text });
      setBody('');
      toast.success('Posted');
    } catch (err) {
      setError(errorMessage(err));
    }
  };

  return (
    <form
      onSubmit={submit}
      data-testid="feed-composer"
      className="rounded-card border border-line bg-white p-4 shadow-card"
    >
      <div className="flex items-start gap-3">
        <Avatar name={name} size={40} />
        <div className="min-w-0 flex-1">
          <label htmlFor="composer-body" className="sr-only">
            Share an update
          </label>
          <textarea
            id="composer-body"
            data-testid="field-post"
            value={body}
            onChange={(e) => setBody(e.target.value)}
            maxLength={5000}
            rows={2}
            placeholder="Share an update, ask a question or say thanks"
            aria-invalid={error ? true : undefined}
            className="w-full resize-none rounded-ctl border border-[#D5E2F5] bg-page px-3 py-2.5 text-sm font-medium placeholder:text-faint"
          />
          {error ? (
            <p role="alert" className="mt-1 text-xs font-semibold text-bad">
              {error}
            </p>
          ) : null}
          <div className="mt-2.5 flex flex-wrap items-center gap-2">
            {KINDS.map((k) => (
              <FilterChip key={k.key} active={kind === k.key} onClick={() => setKind(k.key)}>
                {k.label}
              </FilterChip>
            ))}
            <Button
              type="submit"
              size="md"
              className="ml-auto"
              loading={create.isPending}
              data-testid="btn-post"
            >
              Post
            </Button>
          </div>
        </div>
      </div>
    </form>
  );
}
