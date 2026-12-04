export type ApiErrorCode =
  | 'bad_request'
  | 'unauthenticated'
  | 'forbidden'
  | 'not_found'
  | 'conflict'
  | 'validation_failed'
  | 'rate_limited'
  | 'internal'
  | 'network'
  | 'invalid_response';

/** Error model from the API contract: {"error":{code,message,details,request_id}} */
export class ApiError extends Error {
  readonly status: number;
  readonly code: ApiErrorCode | (string & {});
  readonly details: Record<string, unknown>;
  readonly requestId: string | undefined;

  constructor(init: {
    status: number;
    code: string;
    message: string;
    details?: Record<string, unknown>;
    requestId?: string;
  }) {
    super(init.message);
    this.name = 'ApiError';
    this.status = init.status;
    this.code = init.code;
    this.details = init.details ?? {};
    this.requestId = init.requestId;
  }

  get isUnauthenticated() {
    return this.status === 401 || this.code === 'unauthenticated';
  }
  get isForbidden() {
    return this.status === 403 || this.code === 'forbidden';
  }
  get isValidation() {
    return this.code === 'validation_failed' || this.status === 422;
  }
  /** Field errors for forms: details.fields = {email: "must be valid"} or {email: ["..."]} */
  get fieldErrors(): Record<string, string> {
    const raw = (this.details.fields ?? this.details) as Record<string, unknown>;
    const out: Record<string, string> = {};
    for (const [k, v] of Object.entries(raw)) {
      if (typeof v === 'string') out[k] = v;
      else if (Array.isArray(v) && typeof v[0] === 'string') out[k] = v[0];
    }
    return out;
  }
  /** A message safe to show a person, with the request id so support can trace it. */
  get display(): string {
    const first = this.isValidation ? Object.values(this.fieldErrors)[0] : undefined;
    const msg = first ? `${this.message}: ${first}` : this.message;
    return this.requestId ? `${msg} (ref ${this.requestId})` : msg;
  }
}

export function isApiError(e: unknown): e is ApiError {
  return e instanceof ApiError;
}

export function errorMessage(e: unknown, fallback = 'Something went wrong. Try again.'): string {
  if (isApiError(e)) return e.display;
  if (e instanceof Error && e.message) return e.message;
  return fallback;
}
