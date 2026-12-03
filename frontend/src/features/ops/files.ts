export interface FileRule {
  /** Extension -> max bytes */
  types: Record<string, number>;
  accept: string;
  label: string;
}

const MB = 1024 * 1024;
const GB = 1024 * MB;

export const COURSE_CONTENT_RULE: FileRule = {
  types: { mp4: 2 * GB, pdf: 100 * MB, zip: 500 * MB },
  accept: '.mp4,.pdf,.zip,video/mp4,application/pdf,application/zip',
  label: 'MP4 (up to 2 GB), PDF (up to 100 MB) or SCORM zip (up to 500 MB)',
};

export const POLICY_FILE_RULE: FileRule = {
  types: { pdf: 25 * MB, docx: 25 * MB },
  accept:
    '.pdf,.docx,application/pdf,application/vnd.openxmlformats-officedocument.wordprocessingml.document',
  label: 'PDF or DOCX, up to 25 MB',
};

const MIME: Record<string, string[]> = {
  mp4: ['video/mp4'],
  pdf: ['application/pdf'],
  zip: ['application/zip', 'application/x-zip-compressed'],
  docx: ['application/vnd.openxmlformats-officedocument.wordprocessingml.document'],
};

function ext(name: string): string {
  const i = name.lastIndexOf('.');
  return i < 0 ? '' : name.slice(i + 1).toLowerCase();
}

async function head(file: File, n: number): Promise<Uint8Array | null> {
  try {
    const slice = file.slice(0, n);
    if (typeof slice.arrayBuffer === 'function') return new Uint8Array(await slice.arrayBuffer());
    return await new Promise((resolve) => {
      const r = new FileReader();
      r.onload = () => resolve(new Uint8Array(r.result as ArrayBuffer));
      r.onerror = () => resolve(null);
      r.readAsArrayBuffer(slice);
    });
  } catch {
    return null;
  }
}

const ascii = (b: Uint8Array, from: number, s: string) =>
  s.split('').every((c, i) => b[from + i] === c.charCodeAt(0));

/** Returns an error message, or undefined when the file looks acceptable. */
export async function validateFile(file: File, rule: FileRule): Promise<string | undefined> {
  const e = ext(file.name);
  const max = rule.types[e];
  if (max === undefined) return `This file type is not allowed. Use ${rule.label}.`;
  if (file.size === 0) return 'The file is empty.';
  if (file.size > max) return `The file is too large. Use ${rule.label}.`;
  if (file.type && MIME[e] && !MIME[e].includes(file.type)) return `The file contents do not match .${e}.`;
  const b = await head(file, 12);
  if (b) {
    const ok =
      e === 'pdf'
        ? ascii(b, 0, '%PDF')
        : e === 'zip' || e === 'docx'
          ? ascii(b, 0, 'PK')
          : e === 'mp4'
            ? ascii(b, 4, 'ftyp')
            : true;
    if (!ok) return `The file contents do not match .${e}.`;
  }
  return undefined;
}
