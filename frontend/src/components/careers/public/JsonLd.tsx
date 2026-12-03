import { safeJson } from '@/features/careers/public';

/**
 * Inline schema.org data. `type="application/ld+json"` is data, not script, so the CSP does not block it
 * and no nonce is needed. React would HTML-escape a string child and break the JSON, so this is the one
 * place in the app that sets inner HTML, from `JSON.stringify` with `<`, `>`, `&` and line separators escaped.
 */
export function JsonLd({ data }: { data: Record<string, unknown> }) {
  return (
    <script
      type="application/ld+json"
      // eslint-disable-next-line react/no-danger
      dangerouslySetInnerHTML={{ __html: safeJson(data) }}
    />
  );
}
