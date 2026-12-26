import type {
  ApiErrorBody,
  AuthorOption,
  AutosaveDetail,
  AutosaveWriteInput,
  CommentList,
  EmptyTrashResult,
  MediaItem,
  MediaList,
  NavMenu,
  PostDetail,
  PostList,
  PostWriteInput,
  RevisionDetail,
  RevisionSummary,
  SessionInfo,
  Stats,
  TermDetail,
  TermList,
  TermWriteInput,
} from "./types";
import { adminBase } from "./basePath";

// ForbiddenError signals an authenticated-but-uncapable response (403). Views
// surface it as an "insufficient permissions" state (Req 8.4).
export class ForbiddenError extends Error {
  constructor(message = "insufficient permissions") {
    super(message);
    this.name = "ForbiddenError";
  }
}

// ApiError carries the server error envelope for display in error states.
export class ApiError extends Error {
  code: string;
  status: number;
  constructor(status: number, code: string, message: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
  }
}

// ConflictError signals a 409 from a post update (Req 3.2, 9.3). The admin
// API's conflict response is a deliberately non-standard envelope
// (`{"error":"conflict","currentModified":"..."}`, see adminapi.go's
// jsonHandler) rather than the usual `{error:{code,message}}` shape, so it
// gets its own error type instead of reusing ApiError.
export class ConflictError extends Error {
  currentModified: string;
  constructor(currentModified: string) {
    super("The post changed since it was loaded.");
    this.name = "ConflictError";
    this.currentModified = currentModified;
  }
}

// redirectToLogin sends the browser to the login page, preserving the current
// admin path so the user returns here after authenticating (Req 8.4).
function redirectToLogin(): void {
  const here = window.location.pathname + window.location.search;
  window.location.assign(`/login?redirect=${encodeURIComponent(here)}`);
}

async function get<T>(path: string, signal?: AbortSignal): Promise<T> {
  let res: Response;
  try {
    res = await fetch(`${adminBase}/api${path}`, {
      method: "GET",
      credentials: "include",
      headers: { Accept: "application/json" },
      signal,
    });
  } catch (err) {
    if ((err as Error).name === "AbortError") throw err;
    throw new ApiError(0, "network_error", "Unable to reach the server.");
  }

  if (res.status === 401) {
    // Session expired or absent — bounce to login rather than render an error.
    redirectToLogin();
    throw new ApiError(401, "unauthorized", "authentication required");
  }
  if (res.status === 403) {
    throw new ForbiddenError();
  }

  if (!res.ok) {
    let code = "error";
    let message = `Request failed (${res.status}).`;
    try {
      const body = (await res.json()) as ApiErrorBody;
      if (body?.error) {
        code = body.error.code || code;
        message = body.error.message || message;
      }
    } catch {
      // Non-JSON error body; keep the generic message.
    }
    throw new ApiError(res.status, code, message);
  }

  return (await res.json()) as T;
}


async function send<T>(path: string, init: RequestInit = {}): Promise<T> {
  let res: Response;
  const session = await get<SessionInfo>("/session");
  try {
    res = await fetch(`${adminBase}/api${path}`, {
      ...init,
      credentials: "include",
      headers: {
        Accept: "application/json",
        "X-CSRF-Token": session.csrfToken,
        ...(init.headers || {}),
      },
    });
  } catch (err) {
    if ((err as Error).name === "AbortError") throw err;
    throw new ApiError(0, "network_error", "Unable to reach the server.");
  }

  if (res.status === 401) {
    redirectToLogin();
    throw new ApiError(401, "unauthorized", "authentication required");
  }
  if (res.status === 403) {
    throw new ForbiddenError();
  }
  if (res.status === 409) {
    // adminapi.go's jsonHandler emits a non-standard envelope for conflicts
    // (`{"error":"conflict","currentModified":"..."}`), not the usual
    // `{error:{code,message}}` shape every other error uses.
    let currentModified = "";
    try {
      const body = (await res.json()) as { currentModified?: string };
      currentModified = body?.currentModified ?? "";
    } catch {
      // Fall through with an empty currentModified; ConflictDialog still
      // has enough to prompt a reload even without the exact timestamp.
    }
    throw new ConflictError(currentModified);
  }
  if (!res.ok) {
    let code = "error";
    let message = `Request failed (${res.status}).`;
    try {
      const body = (await res.json()) as ApiErrorBody;
      if (body?.error) {
        code = body.error.code || code;
        message = body.error.message || message;
      }
    } catch {}
    throw new ApiError(res.status, code, message);
  }
  if (res.status === 204) return undefined as T;
  return (await res.json()) as T;
}
export const api = {
  session: (signal?: AbortSignal) => get<SessionInfo>("/session", signal),
  stats: (signal?: AbortSignal) => get<Stats>("/stats", signal),
  posts: (
    params: { page?: number; perPage?: number; type?: string; status?: string; search?: string; author?: number },
    signal?: AbortSignal,
  ) => {
    const q = new URLSearchParams();
    if (params.page) q.set("page", String(params.page));
    if (params.perPage) q.set("perPage", String(params.perPage));
    if (params.type) q.set("type", params.type);
    if (params.status) q.set("status", params.status);
    if (params.search) q.set("search", params.search);
    if (params.author) q.set("author", String(params.author));
    const qs = q.toString();
    return get<PostList>(`/posts${qs ? `?${qs}` : ""}`, signal);
  },
  authors: (signal?: AbortSignal) => get<{ authors: AuthorOption[] }>("/authors", signal),
  post: (id: number | string, signal?: AbortSignal) =>
    get<PostDetail>(`/posts/${id}`, signal),
  comments: (params: { page?: number; perPage?: number; status?: string; postId?: number }, signal?: AbortSignal) => {
    const q = new URLSearchParams();
    if (params.page) q.set("page", String(params.page));
    if (params.perPage) q.set("perPage", String(params.perPage));
    if (params.status) q.set("status", params.status);
    if (params.postId) q.set("postId", String(params.postId));
    const qs = q.toString();
    return get<CommentList>(`/comments${qs ? `?${qs}` : ""}`, signal);
  },
  moderateComment: (id: number, status: string) =>
    send<{ id: number; status: string }>(`/comments/${id}/status`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ status }),
    }),
  media: (
    params: { page?: number; perPage?: number; parentId?: number; search?: string; type?: string; after?: string; before?: string },
    signal?: AbortSignal,
  ) => {
    const q = new URLSearchParams();
    if (params.page) q.set("page", String(params.page));
    if (params.perPage) q.set("perPage", String(params.perPage));
    if (params.parentId) q.set("parentId", String(params.parentId));
    if (params.search) q.set("search", params.search);
    if (params.type) q.set("type", params.type);
    if (params.after) q.set("after", params.after);
    if (params.before) q.set("before", params.before);
    const qs = q.toString();
    return get<MediaList>(`/media${qs ? `?${qs}` : ""}`, signal);
  },
  uploadMedia: (file: File) => {
    const form = new FormData();
    form.append("file", file);
    return send<MediaItem>("/media", { method: "POST", body: form });
  },
  attachMedia: (id: number, parentId: number) =>
    send<{ id: number; parentId: number }>(`/media/${id}/attach`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ parentId }),
    }),
  menus: (signal?: AbortSignal) => get<{ items: NavMenu[] }>("/menus", signal),
  createPost: (body: PostWriteInput) =>
    send<PostDetail>("/posts", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  updatePost: (id: number | string, body: PostWriteInput) =>
    send<PostDetail>(`/posts/${id}`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  // deletePost trashes by default; {force: true} deletes permanently (Req 18.3-18.4).
  deletePost: (id: number | string, opts?: { force?: boolean }) =>
    send<void>(`/posts/${id}${opts?.force ? "?force=true" : ""}`, {
      method: "DELETE",
    }),
  // restorePost un-trashes; status ("previous" or a status name) is optional.
  restorePost: (id: number | string, status?: string) =>
    send<PostDetail>(`/posts/${id}/restore`, {
      method: "POST",
      ...(status
        ? {
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ status }),
          }
        : {}),
    }),
  emptyTrash: (type: string) =>
    send<EmptyTrashResult>("/posts/empty-trash", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ type }),
    }),
  listTerms: (taxonomy: string, signal?: AbortSignal) =>
    get<TermList>(`/terms?taxonomy=${encodeURIComponent(taxonomy)}`, signal),
  createTerm: (body: TermWriteInput) =>
    send<TermDetail>("/terms", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  updateTerm: (id: number | string, body: TermWriteInput) =>
    send<TermDetail>(`/terms/${id}`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  deleteTerm: (id: number | string) =>
    send<void>(`/terms/${id}`, { method: "DELETE" }),
  listRevisions: (postId: number | string, signal?: AbortSignal) =>
    get<RevisionSummary[]>(`/posts/${postId}/revisions`, signal),
  getRevision: (postId: number | string, revisionId: number | string, signal?: AbortSignal) =>
    get<RevisionDetail>(`/posts/${postId}/revisions/${revisionId}`, signal),
  restoreRevision: (postId: number | string, revisionId: number | string) =>
    send<PostDetail>(`/posts/${postId}/revisions/${revisionId}/restore`, {
      method: "POST",
    }),
  getAutosave: (postId: number | string, signal?: AbortSignal) =>
    get<AutosaveDetail>(`/posts/${postId}/autosave`, signal),
  saveAutosave: (postId: number | string, body: AutosaveWriteInput) =>
    send<AutosaveDetail>(`/posts/${postId}/autosave`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
};
