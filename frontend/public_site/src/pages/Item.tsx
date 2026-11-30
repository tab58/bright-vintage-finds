import { useEffect, useRef, useState } from 'react';
import { useParams, useNavigate, Link } from 'react-router-dom';
import {
  Archive,
  Camera,
  ChevronLeft,
  Images,
  Pencil,
  Plus,
  RotateCcw,
  Tag,
  Trash2,
  Undo2,
  X,
} from 'lucide-react';
import { ChipPicker } from '@/components/chip-picker';
import {
  ACCEPTED_IMAGE_TYPES,
  toUploadableImage,
} from '@/components/image-upload';
import {
  emptyFields,
  fieldsFromItem,
  fieldsToBody,
  ItemFieldCards,
  ItemSummaryCards,
  NotesCard,
  type ItemFields,
} from '@/components/item-fields';
import { ListItDialog } from '@/components/list-it-dialog';
import { PhotoDeleteDialog } from '@/components/photo-delete-dialog';
import { itemSubtitle } from '@/inventory/display';
import { classifyDeleteError } from '@/inventory/photo-delete';
import {
  canAddPhotos as photosEditable,
  canDelete as deletable,
  canDeletePhoto,
  canPushToWhatnot,
  missingForWhatnot,
  canList as listable,
  isReadOnly,
  STATUS_LABEL,
} from '@/inventory/rules';
import {
  CUSTOM_PLACE,
  isSaleReady,
  resolvePlaceId,
  saleDefaults,
  toSaleBody,
  type SaleDraft,
} from '@/inventory/sale';
import { centsToInput } from '@/lib/money';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import {
  createLabel,
  createSellingPlace,
  deleteItem,
  deleteItemImage,
  getItem,
  listItemImages,
  listLabels,
  listSellingPlaces,
  markItemSold,
  pushItemToWhatnot,
  updateItem,
  uploadImage,
  type Item,
  type ItemImage,
  type ItemStatus,
  type Label as LabelRow,
  type SellingPlace,
} from '../api/client';

// Native select styled like the shadcn Input; on a phone iOS renders its own
// picker, which beats any custom listbox.
const selectClass =
  'h-11 w-full rounded-md border bg-transparent px-3 text-[15px] shadow-xs outline-none focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 disabled:opacity-50';

const STATUS_STYLE: Record<ItemStatus, string> = {
  draft: 'bg-secondary text-secondary-foreground',
  listed: 'bg-primary text-primary-foreground',
  sold: 'bg-emerald-600 text-white',
  archived: 'bg-muted text-muted-foreground',
};

// What the Whatnot card's pill says. "Draft on Whatnot": the push creates the
// product but leaves publishing it to the owner.
const WHATNOT_STATUS = {
  none: 'Not sent',
  pending: 'Sending…',
  synced: 'Draft on Whatnot',
  failed: 'Push failed',
} as const;

export default function ItemPage() {
  const { id } = useParams();
  const navigate = useNavigate();

  const [item, setItem] = useState<Item | null>(null);
  const [fields, setFields] = useState<ItemFields>(emptyFields);
  const [images, setImages] = useState<ItemImage[]>([]);
  const [places, setPlaces] = useState<SellingPlace[]>([]);
  const [labels, setLabels] = useState<LabelRow[]>([]);
  const [checkedPlaces, setCheckedPlaces] = useState<Set<string>>(new Set());
  const [checkedLabels, setCheckedLabels] = useState<Set<string>>(new Set());
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  // sale figures, shown read-only on a sold item
  const [soldPrice, setSoldPrice] = useState('');
  const [soldAt, setSoldAt] = useState('');

  const [sellOpen, setSellOpen] = useState(false);
  const [listOpen, setListOpen] = useState(false);
  const [confirmDelete, setConfirmDelete] = useState(false);
  // The photo the confirm dialog was opened for. Null when no dialog is open.
  const [photoToDelete, setPhotoToDelete] = useState<string | null>(null);
  // The outcome of the last photo delete, shown as a notice under the strip.
  // `retry` is present only for the outcomes the owner may retry by hand.
  const [photoNotice, setPhotoNotice] = useState<{
    message: string;
    retry?: string;
  } | null>(null);
  // A photo delete that found the item itself gone: there is no surface left,
  // so the page shows the not-found notice instead of a strip.
  const [itemGone, setItemGone] = useState(false);
  // Set when the API refused with the draft-only 409: the item is no longer a
  // draft, so the strip drops the per-photo affordance even before the reload
  // catches up (S-4b, S-35).
  const [photoDeletesBlocked, setPhotoDeletesBlocked] = useState(false);
  const cameraInput = useRef<HTMLInputElement>(null);
  const libraryInput = useRef<HTMLInputElement>(null);
  // Details are read-only until the owner deliberately opens the form.
  const [editing, setEditing] = useState(false);

  useEffect(() => {
    if (!id) return;
    getItem(id)
      .then(seed)
      .catch((e) => setError(String(e)));
    listItemImages(id)
      .then(setImages)
      .catch(() => {});
    listSellingPlaces()
      .then(setPlaces)
      .catch(() => {});
    listLabels()
      .then(setLabels)
      .catch(() => {});
  }, [id]);

  // Seed every field from the loaded item; without this a save would blank
  // whatever was left empty.
  function seed(it: Item) {
    setItem(it);
    setFields(fieldsFromItem(it));
    setCheckedPlaces(new Set(it.selling_place_ids));
    setCheckedLabels(new Set(it.label_ids));
    setSoldPrice(centsToInput(it.sold_price_cents));
    setSoldAt(it.sold_at?.slice(0, 10) ?? '');
  }

  async function run(what: string, fn: () => Promise<Item>) {
    setBusy(true);
    setError(null);
    try {
      seed(await fn());
    } catch (e) {
      setError(`${what} failed: ${String(e)}`);
    } finally {
      setBusy(false);
    }
  }

  // Photos upload straight away here: the item already exists, so there is
  // nothing to stage them against.
  async function addPhotos(fileList: FileList | null, itemId: string) {
    const picked = Array.from(fileList ?? []);
    if (picked.length === 0) return;
    setBusy(true);
    setError(null);
    try {
      for (const file of picked)
        await uploadImage(itemId, await toUploadableImage(file));
      setImages(await listItemImages(itemId));
    } catch (e) {
      setError(
        `Photo upload failed: ${String(e instanceof Error ? e.message : e)}`,
      );
    } finally {
      setBusy(false);
    }
  }

  if (itemGone) {
    return (
      <main className="mx-auto flex max-w-[480px] flex-col gap-2 p-4 pt-[calc(1rem+env(safe-area-inset-top,0px))]">
        <p className="text-sm text-destructive">
          This item no longer exists — it was deleted from another device.
          Return to the inventory list.
        </p>
        <Link to="/inventory" className="text-sm underline">
          ← Back to inventory
        </Link>
      </main>
    );
  }

  if (error && !item) {
    return (
      <main className="mx-auto flex max-w-[480px] flex-col gap-2 p-4 pt-[calc(1rem+env(safe-area-inset-top,0px))]">
        <p className="text-sm text-destructive">{error}</p>
        <Link to="/inventory" className="text-sm underline">
          ← Back
        </Link>
      </main>
    );
  }
  if (!item) {
    return (
      <main className="mx-auto max-w-[480px] p-4 pt-[calc(1rem+env(safe-area-inset-top,0px))]">
        <p className="text-sm text-muted-foreground">Loading…</p>
      </main>
    );
  }

  const readOnly = isReadOnly(item);
  const canAddPhotos = photosEditable(item);
  const canDelete = deletable(item);
  // Whatnot needs a package size and weight, so ticking it raises the bar
  // for listing. Read from the ticked set: that is what the list move saves.
  const whatnotMissing = missingForWhatnot(
    item,
    places.filter((p) => checkedPlaces.has(p.id)).map((p) => p.name),
  );
  const canList = listable(checkedPlaces) && whatnotMissing.length === 0;
  // Deleting one photo shares the add-photos gate (a draft), not canDelete:
  // an ever-listed draft still allows it (S-8).
  const photoDeletable = canDeletePhoto(item) && !photoDeletesBlocked;

  // Confirmed photo delete: the only path that sends the request. The outcome
  // is classified from the thrown error (inventory/photo-delete.ts) and each
  // branch renders its own state; nothing is silently retried.
  const deletePhoto = async (imageId: string) => {
    setBusy(true);
    setError(null);
    setPhotoNotice(null);
    try {
      await deleteItemImage(item.id, imageId);
      setPhotoToDelete(null);
      setImages(await listItemImages(item.id));
    } catch (e) {
      const outcome = classifyDeleteError(e);
      setPhotoToDelete(null);
      if (outcome.kind === 'item-not-found') {
        // No item surface is left to keep a strip on; show the notice and an
        // explicit way back instead.
        setItemGone(true);
      } else if (outcome.kind === 'photo-not-found') {
        // The photo is already gone, so reload the strip without it and say so.
        setImages(await listItemImages(item.id).catch(() => images));
        setPhotoNotice({ message: 'That photo is already gone.' });
      } else if (outcome.kind === 'not-a-draft') {
        // The item is no longer a draft: show the message and drop the
        // affordance, without retrying (S-4b).
        setPhotoDeletesBlocked(true);
        setPhotoNotice({ message: outcome.message });
      } else {
        // failure (503/500-class) and no-response both keep the photo; the
        // latter is reported as an unknown result with an explicit retry.
        setPhotoNotice({
          message:
            outcome.kind === 'no-response'
              ? `Delete failed — we could not reach the server, so it may or may not have been deleted. ${outcome.message}`
              : `Delete failed: ${outcome.message}`,
          retry: outcome.retryable ? imageId : undefined,
        });
      }
    } finally {
      setBusy(false);
    }
  };

  function toggle(
    set: Set<string>,
    id: string,
    apply: (s: Set<string>) => void,
  ) {
    const next = new Set(set);
    if (next.has(id)) next.delete(id);
    else next.add(id);
    apply(next);
  }

  const saveEdits = () =>
    run('Save', () =>
      updateItem(item.id, {
        ...fieldsToBody(fields),
        selling_place_ids: [...checkedPlaces],
        label_ids: [...checkedLabels],
      }),
    );

  const setStatus = (status: ItemStatus, what: string) =>
    run(what, () => updateItem(item.id, { name: item.name, status }));

  async function addPlace(name: string) {
    try {
      const p = await createSellingPlace(name);
      setPlaces((prev) => [...prev, p]);
      setCheckedPlaces((prev) => new Set(prev).add(p.id));
    } catch (e) {
      setError(String(e));
    }
  }

  async function addLabel(name: string) {
    try {
      const l = await createLabel(name);
      setLabels((prev) => [...prev, l]);
      setCheckedLabels((prev) => new Set(prev).add(l.id));
    } catch (e) {
      setError(String(e));
    }
  }

  const subtitle = itemSubtitle(item);

  return (
    <div className="min-h-dvh bg-muted/40">
      <header className="sticky top-0 z-30 border-b bg-background/85 pt-[env(safe-area-inset-top,0px)] backdrop-blur-md">
        <div className="flex h-14 items-center gap-1 px-2">
          <Button
            variant="ghost"
            size="icon"
            onClick={() => navigate('/inventory')}
            aria-label="Back"
          >
            <ChevronLeft className="size-5" />
          </Button>
          <div className="min-w-0 flex-1">
            <h1 className="truncate text-[17px] leading-tight font-semibold tracking-tight">
              {item.title}
            </h1>
            <p className="truncate text-xs text-muted-foreground">{subtitle}</p>
          </div>
          <span
            className={`rounded-full px-2.5 py-1 text-[11px] font-semibold ${STATUS_STYLE[item.status]}`}
          >
            {STATUS_LABEL[item.status]}
          </span>
        </div>
      </header>

      {(images.length > 0 || canAddPhotos) && (
        <div className="border-b bg-background">
          <div className="flex gap-2 overflow-x-auto px-4 py-3">
            {images.length === 0 && (
              <p className="py-4 text-sm text-muted-foreground">
                No photos yet.
              </p>
            )}
            {images.map((img, i) => (
              <div
                key={img.id}
                className="relative size-24 shrink-0 overflow-hidden rounded-md border"
              >
                <img
                  src={img.url}
                  alt={item.name}
                  className="size-full object-cover"
                />
                {i === 0 && (
                  <span className="absolute top-1 left-1 rounded bg-black/60 px-1.5 py-0.5 text-[10px] font-medium text-white">
                    Cover
                  </span>
                )}
                {photoDeletable && (
                  <button
                    type="button"
                    onClick={() => {
                      setPhotoNotice(null);
                      setPhotoToDelete(img.id);
                    }}
                    aria-label={`Delete photo ${i + 1}`}
                    className="absolute top-1 right-1 rounded-full bg-black/60 p-0.5 text-white"
                  >
                    <X className="size-3" />
                  </button>
                )}
              </div>
            ))}
            {canAddPhotos && (
              <button
                type="button"
                onClick={() => libraryInput.current?.click()}
                aria-label="Add photos"
                className="flex size-24 shrink-0 items-center justify-center rounded-md border border-dashed bg-muted/50 text-muted-foreground"
              >
                <Plus className="size-5" />
              </button>
            )}
          </div>
          {photoNotice && (
            <div className="flex items-center gap-2 px-4 pb-3">
              <p className="min-w-0 flex-1 text-sm text-destructive">
                {photoNotice.message}
              </p>
              {photoNotice.retry && (
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => void deletePhoto(photoNotice.retry!)}
                  className="shrink-0 text-sm font-medium underline"
                >
                  Retry
                </button>
              )}
            </div>
          )}
        </div>
      )}

      <main className="space-y-4 px-4 pt-4 pb-44">
        {readOnly && (
          <p className="rounded-md border bg-background px-3 py-2 text-sm text-muted-foreground">
            {item.status === 'sold'
              ? 'Sold items are a record of the sale and cannot be edited.'
              : 'Archived items are read-only. Restore it to draft to make changes.'}
          </p>
        )}

        {item.status === 'sold' && (
          <Card>
            <CardContent className="space-y-0">
              <h2 className="pb-2 text-sm font-semibold">Sale</h2>
              <SaleRow
                label="Sold for"
                value={soldPrice ? `$${soldPrice}` : '—'}
              />
              <SaleRow label="Sold on" value={soldAt || '—'} />
              <SaleRow label="Sold at" value={item.sold_place ?? '—'} />
            </CardContent>
          </Card>
        )}

        {(item.whatnot || canPushToWhatnot(item)) && (
          <Card>
            <CardContent className="space-y-2">
              <div className="flex items-center justify-between">
                <h2 className="text-sm font-semibold">Whatnot</h2>
                <span className="rounded-full bg-secondary px-2 py-0.5 text-[11px] font-medium text-secondary-foreground">
                  {WHATNOT_STATUS[item.whatnot?.status ?? 'none']}
                </span>
              </div>
              {item.whatnot?.status === 'failed' && (
                <p className="text-sm text-destructive">
                  {item.whatnot.last_error}
                </p>
              )}
              {item.whatnot?.product_url && (
                <a
                  className="text-sm underline"
                  href={item.whatnot.product_url}
                  target="_blank"
                  rel="noreferrer"
                >
                  Open on Whatnot
                </a>
              )}
              {canPushToWhatnot(item) && (
                <Button
                  variant="outline"
                  className="h-11 w-full"
                  disabled={busy}
                  onClick={() =>
                    run('Whatnot push', () => pushItemToWhatnot(item.id))
                  }
                >
                  {item.whatnot ? 'Retry push' : 'Push to Whatnot'}
                </Button>
              )}
            </CardContent>
          </Card>
        )}

        {canAddPhotos && (
          <Card>
            <CardContent className="space-y-3">
              <div className="flex items-center justify-between">
                <h2 className="text-sm font-semibold">Photos</h2>
                <span className="rounded-full bg-secondary px-2 py-0.5 text-[11px] font-medium text-secondary-foreground">
                  {images.length}
                </span>
              </div>
              <div className="flex gap-2">
                <Button
                  className="h-11 flex-1"
                  disabled={busy}
                  onClick={() => cameraInput.current?.click()}
                >
                  <Camera /> {busy ? 'Uploading…' : 'Take photo'}
                </Button>
                <Button
                  variant="outline"
                  className="h-11 flex-1"
                  disabled={busy}
                  onClick={() => libraryInput.current?.click()}
                >
                  <Images /> Library
                </Button>
              </div>
              <input
                ref={cameraInput}
                type="file"
                accept={ACCEPTED_IMAGE_TYPES}
                capture="environment"
                hidden
                onChange={(e) => {
                  void addPhotos(e.target.files, item.id);
                  e.target.value = '';
                }}
              />
              <input
                ref={libraryInput}
                type="file"
                accept={ACCEPTED_IMAGE_TYPES}
                multiple
                hidden
                onChange={(e) => {
                  void addPhotos(e.target.files, item.id);
                  e.target.value = '';
                }}
              />
            </CardContent>
          </Card>
        )}

        {editing ? (
          <>
            <ItemFieldCards
              value={fields}
              onChange={setFields}
              idPrefix="item"
            />
            <div className="flex gap-2">
              <Button
                variant="ghost"
                className="h-11 flex-1"
                disabled={busy}
                onClick={() => {
                  setFields(fieldsFromItem(item));
                  setEditing(false);
                }}
              >
                Cancel
              </Button>
              <Button
                className="h-11 flex-1"
                disabled={busy}
                onClick={async () => {
                  await saveEdits();
                  setEditing(false);
                }}
              >
                Save details
              </Button>
            </div>
          </>
        ) : (
          <>
            <ItemSummaryCards value={fields} />
            {!readOnly && (
              <Button
                variant="outline"
                className="h-11 w-full"
                onClick={() => setEditing(true)}
              >
                <Pencil /> Edit details
              </Button>
            )}
          </>
        )}

        {!editing && (
          <ChipPicker
            title="Selling places"
            hint={
              item.status === 'draft'
                ? 'Pick at least one to list it'
                : 'Where this item is listed'
            }
            rows={places}
            checked={checkedPlaces}
            onToggle={(id) => toggle(checkedPlaces, id, setCheckedPlaces)}
            onAdd={addPlace}
            addPlaceholder="Add place…"
            disabled={readOnly}
          />
        )}

        {!editing && (
          <ChipPicker
            title="Labels"
            hint="For searching later"
            rows={labels}
            checked={checkedLabels}
            onToggle={(id) => toggle(checkedLabels, id, setCheckedLabels)}
            onAdd={addLabel}
            addPlaceholder="Add label…"
            disabled={readOnly}
          />
        )}

        {!editing &&
          (readOnly ? (
            <Card>
              <CardContent className="space-y-1">
                <h2 className="text-sm font-semibold">Notes</h2>
                <p className="text-[15px] whitespace-pre-wrap text-muted-foreground">
                  {fields.notes || '—'}
                </p>
              </CardContent>
            </Card>
          ) : (
            <NotesCard value={fields} onChange={setFields} idPrefix="item" />
          ))}

        {!readOnly && !editing && (
          <Button
            variant="outline"
            className="h-11 w-full"
            onClick={saveEdits}
            disabled={busy}
          >
            Save changes
          </Button>
        )}

        {error && (
          <p className="rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-sm text-destructive">
            {error}
          </p>
        )}
      </main>

      <div className="fixed inset-x-0 bottom-0 z-30 border-t bg-background/90 pb-[calc(1.5rem+env(safe-area-inset-bottom,0px))] backdrop-blur-md">
        <div className="flex flex-col gap-2 px-4 pt-3">
          {item.status === 'draft' && (
            <>
              <Button
                className="h-12 w-full text-[15px]"
                disabled={busy || !canList}
                onClick={() => setListOpen(true)}
              >
                <Tag /> List it
              </Button>
              {!canList && (
                <p className="text-center text-xs text-muted-foreground">
                  {whatnotMissing.length > 0
                    ? `Whatnot needs ${whatnotMissing.join(', ')} — add it in Edit details, or untick Whatnot`
                    : 'Pick a selling place first'}
                </p>
              )}
              {canDelete ? (
                <Button
                  variant="ghost"
                  className="h-9 w-full text-destructive hover:text-destructive"
                  disabled={busy}
                  onClick={() => setConfirmDelete(true)}
                >
                  <Trash2 /> Delete item
                </Button>
              ) : (
                <Button
                  variant="ghost"
                  className="h-9 w-full text-muted-foreground"
                  disabled={busy}
                  onClick={() => setStatus('archived', 'Archive')}
                >
                  <Archive /> Archive
                </Button>
              )}
            </>
          )}

          {item.status === 'listed' && (
            <>
              <Button
                className="h-12 w-full text-[15px]"
                disabled={busy}
                onClick={() => setSellOpen(true)}
              >
                Mark sold
              </Button>
              <div className="flex gap-2">
                <Button
                  variant="ghost"
                  className="h-9 flex-1 text-muted-foreground"
                  disabled={busy}
                  onClick={() => setStatus('draft', 'Unlist')}
                >
                  <Undo2 /> Unlist
                </Button>
                <Button
                  variant="ghost"
                  className="h-9 flex-1 text-muted-foreground"
                  disabled={busy}
                  onClick={() => setStatus('archived', 'Archive')}
                >
                  <Archive /> Archive
                </Button>
              </div>
            </>
          )}

          {item.status === 'archived' && (
            <>
              <Button
                className="h-12 w-full text-[15px]"
                disabled={busy}
                onClick={() => setStatus('draft', 'Restore')}
              >
                <RotateCcw /> Restore to draft
              </Button>
              <Button
                variant="ghost"
                className="h-9 w-full text-destructive hover:text-destructive"
                disabled={busy}
                onClick={() => setConfirmDelete(true)}
              >
                <Trash2 /> Delete item
              </Button>
            </>
          )}

          {item.status === 'sold' && (
            <p className="text-center text-sm text-muted-foreground">
              Sold {item.sold_at?.slice(0, 10)}
              {item.sold_place ? ` · ${item.sold_place}` : ''}
            </p>
          )}
        </div>
      </div>

      <Dialog open={confirmDelete} onOpenChange={setConfirmDelete}>
        <DialogContent className="sm:max-w-[360px]">
          <DialogHeader>
            <DialogTitle>Delete this item?</DialogTitle>
          </DialogHeader>
          <p className="text-sm text-muted-foreground">
            “{item.title}” and its photos will be removed. This cannot be undone
            from the app.
          </p>
          <DialogFooter>
            <div className="flex w-full gap-2">
              <Button
                variant="ghost"
                className="h-11 flex-1"
                onClick={() => setConfirmDelete(false)}
              >
                Cancel
              </Button>
              <Button
                className="h-11 flex-1 bg-destructive text-white hover:bg-destructive/90"
                disabled={busy}
                onClick={async () => {
                  setBusy(true);
                  try {
                    await deleteItem(item.id);
                    navigate('/inventory');
                  } catch (e) {
                    setError(`Delete failed: ${String(e)}`);
                    setBusy(false);
                    setConfirmDelete(false);
                  }
                }}
              >
                Delete
              </Button>
            </div>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <PhotoDeleteDialog
        open={photoToDelete !== null}
        onOpenChange={(open) => {
          if (!open) setPhotoToDelete(null);
        }}
        itemName={item.title}
        onConfirm={() => deletePhoto(photoToDelete!)}
      />

      <ListItDialog
        open={listOpen}
        onOpenChange={setListOpen}
        itemName={item.title}
        defaultPriceCents={item.listing_price_cents}
        onConfirm={async (priceCents) => {
          await run('List', () =>
            updateItem(item.id, {
              name: item.name,
              status: 'listed',
              listing_price_cents: priceCents,
            }),
          );
          setListOpen(false);
        }}
      />

      <MarkSoldDialog
        open={sellOpen}
        onOpenChange={setSellOpen}
        places={places}
        defaultPlaceId={item.selling_place_ids[0] ?? ''}
        defaultPriceCents={item.listing_price_cents}
        onCreatePlace={async (name) => {
          const p = await createSellingPlace(name);
          setPlaces((prev) => [...prev, p]);
          return p;
        }}
        onConfirm={async (sale) => {
          await run('Mark sold', () => markItemSold(item.id, sale));
          setSellOpen(false);
        }}
      />
    </div>
  );
}

function SaleRow({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex items-baseline justify-between gap-4 border-b py-2 last:border-b-0">
      <span className="text-xs text-muted-foreground">{label}</span>
      <span className="text-right text-[15px]">{value}</span>
    </div>
  );
}

function MarkSoldDialog({
  open,
  onOpenChange,
  places,
  defaultPlaceId,
  defaultPriceCents,
  onCreatePlace,
  onConfirm,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  places: SellingPlace[];
  defaultPlaceId: string;
  /** Most items sell at ask, so the listing price is the starting guess. */
  defaultPriceCents?: number;
  onCreatePlace: (name: string) => Promise<SellingPlace>;
  onConfirm: (sale: {
    sold_at: string;
    sold_price_cents: number;
    sold_place_id: string;
  }) => Promise<void>;
}) {
  const [draft, setDraft] = useState<SaleDraft>(() =>
    saleDefaults(defaultPlaceId, defaultPriceCents),
  );
  const [customName, setCustomName] = useState('');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const { price, date, placeId } = draft;

  useEffect(() => {
    if (open) {
      setDraft(saleDefaults(defaultPlaceId, defaultPriceCents));
      setCustomName('');
      setError(null);
    }
  }, [open, defaultPlaceId, defaultPriceCents]);

  const custom = placeId === CUSTOM_PLACE;
  const ready = isSaleReady(draft, customName);

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-[420px]">
        <DialogHeader>
          <DialogTitle>Mark sold</DialogTitle>
        </DialogHeader>
        <div className="space-y-4">
          <div className="space-y-2">
            <Label htmlFor="sale-place">Sold at</Label>
            <select
              id="sale-place"
              className={selectClass}
              value={placeId}
              onChange={(e) => setDraft({ ...draft, placeId: e.target.value })}
            >
              <option value="">Choose a place…</option>
              {places.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                </option>
              ))}
              <option value={CUSTOM_PLACE}>Custom…</option>
            </select>
          </div>
          {custom && (
            <div className="space-y-2">
              <Label htmlFor="sale-custom">New place name</Label>
              <Input
                id="sale-custom"
                className="h-11"
                placeholder="Pickup, flea market, a friend…"
                value={customName}
                onChange={(e) => setCustomName(e.target.value)}
              />
              <p className="text-xs text-muted-foreground">
                Saved to your selling places, so you can filter by it later.
              </p>
            </div>
          )}
          <div className="grid grid-cols-2 gap-3">
            <div className="space-y-2">
              <Label htmlFor="sale-price">Sale price</Label>
              <div className="relative">
                <span className="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-muted-foreground">
                  $
                </span>
                <Input
                  id="sale-price"
                  className="h-11 pl-7"
                  inputMode="decimal"
                  placeholder="0.00"
                  value={price}
                  onChange={(e) =>
                    setDraft({ ...draft, price: e.target.value })
                  }
                />
              </div>
            </div>
            <div className="space-y-2">
              <Label htmlFor="sale-date">Date</Label>
              <Input
                id="sale-date"
                type="date"
                className="h-11"
                value={date}
                onChange={(e) => setDraft({ ...draft, date: e.target.value })}
              />
            </div>
          </div>
        </div>
        {error && <p className="text-sm text-destructive">{error}</p>}
        <DialogFooter>
          <Button
            className="h-11 w-full"
            disabled={!ready || saving}
            onClick={async () => {
              setSaving(true);
              try {
                const placeId = await resolvePlaceId(
                  draft,
                  customName,
                  places,
                  onCreatePlace,
                );
                await onConfirm(toSaleBody(draft, placeId));
              } catch (e) {
                setError(String(e));
              } finally {
                setSaving(false);
              }
            }}
          >
            {saving ? 'Saving…' : 'Confirm sale'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
