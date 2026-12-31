import { api } from './client';

// El menú de una tienda de plataforma desde el POS (spec 123). Nada de esto manda el menú: la pantalla
// solo prepara cambios y confirma la revisión que armó el servidor.

export type MenuManager = 'platform' | 'pos';
export type UploadStatus = 'in_progress' | 'uploaded' | 'rejected' | 'unconfirmed';

export interface PublishedItem {
  externalId: string;
  kind: 'platillo' | 'opcion';
  name: string;
  category: string;
  price: string;
  linkedProductId: number | null;
  counterPrice: string | null;
  /** Quién lo agotó; null = se vende. */
  out: 'pos' | 'uber' | null;
}

export interface MenuChange {
  id: number;
  action: 'price' | 'add' | 'remove';
  externalId: string | null;
  productId: number | null;
  name: string;
  price: string | null;
}

export interface PublishedMenu {
  manager: MenuManager;
  readAt: string;
  items: PublishedItem[];
  changes: MenuChange[];
  openUpload: { id: number; status: UploadStatus } | null;
  outByPos: number;
}

export type MenuChangeInput =
  | { action: 'price'; externalId: string; price: string }
  | { action: 'remove'; externalId: string }
  | { action: 'add'; productId: number; price: string };

export interface MenuReviewRow {
  kind: 'price' | 'added' | 'removed' | 'other';
  name: string;
  before: string | null;
  after: string | null;
  /** Los extras que se publican con un platillo que entra. */
  extras: { name: string; price: string }[];
}

export interface MenuReviewResult {
  fingerprint: string;
  changes: MenuReviewRow[];
  skipped: { changeId: number; name: string; reason: 'product_inactive' | 'item_gone' | 'already_published' }[];
  wouldBeEmpty: boolean;
}

export interface UploadResult { id: number; status: UploadStatus }

export interface MenuUpload extends UploadResult {
  changeCount: number;
  restoredFrom: number | null;
  by: string;
  at: string;
}

export interface PublishedDish {
  name: string;
  stores: string[];
  refs: { connectionId: number; externalId: string }[];
  out: boolean;
}

const root = (id: number) => `/admin/platform-menus/connections/${id}`;

export const platformMenuApi = {
  setManager: (id: number, manager: MenuManager) => api.put<void>(`${root(id)}/menu-manager`, { manager }),
  published: (id: number) => api.get<PublishedMenu>(`${root(id)}/published-menu`),
  saveChange: (id: number, change: MenuChangeInput) => api.put<{ id: number }>(`${root(id)}/menu-changes`, change),
  discardChange: (id: number, changeId: number) => api.del<void>(`${root(id)}/menu-changes/${changeId}`),
  review: (id: number, restoreFrom?: number) => api.post<MenuReviewResult>(`${root(id)}/menu-review`, { restoreFrom }),
  upload: (id: number, fingerprint: string, restoreFrom?: number) =>
    api.post<UploadResult>(`${root(id)}/menu-uploads`, { fingerprint, restoreFrom }),
  uploads: (id: number) => api.get<{ uploads: MenuUpload[] }>(`${root(id)}/menu-uploads`).then((r) => r.uploads),
  check: (id: number, uploadId: number) => api.post<UploadResult>(`${root(id)}/menu-uploads/${uploadId}/check`, {}),
  // Los platillos publicados que se agotan a mano, con el permiso de «Se acabó». Sin texto, los agotados.
  dishes: (q: string) => api.get<{ items: PublishedDish[] }>(`/stock/platform-items?q=${encodeURIComponent(q)}`).then((r) => r.items),
  setDishes: (refs: PublishedDish['refs'], out: boolean) => api.put<{ stillOut: boolean }>('/stock/platform-items', { refs, out }),
};

export const publishedMenuKey = (id: number) => ['published-menu', id] as const;
export const menuUploadsKey = (id: number) => ['menu-uploads', id] as const;
