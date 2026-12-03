/** Serialise JSON for an inline ld+json block without letting content close the script tag. */
export function safeJsonLd(value: unknown): string {
  return JSON.stringify(value)
    .replace(/</g, '\\u003c')
    .replace(/>/g, '\\u003e')
    .replace(/&/g, '\\u0026')
    .replaceAll(String.fromCharCode(0x2028), '\\u2028')
    .replaceAll(String.fromCharCode(0x2029), '\\u2029');
}

/**
 * The one sanctioned inline-HTML component. `type="application/ld+json"` is data, not script, so the CSP does not
 * block it and no nonce is needed. React would HTML-escape a string child and break the JSON, so the payload is set
 * as inner HTML from `JSON.stringify` with `<`, `>`, `&` and line separators escaped (see `safeJsonLd`).
 * Never pass strings that are already serialised; pass the object.
 */
export function JsonLd({ data }: { data: Record<string, unknown> }) {
  return (
    <script
      type="application/ld+json"
      // eslint-disable-next-line react/no-danger -- sanctioned: escaped JSON data block, see above
      dangerouslySetInnerHTML={{ __html: safeJsonLd(data) }}
    />
  );
}
