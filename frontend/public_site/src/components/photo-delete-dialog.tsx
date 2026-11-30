import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';

// Confirming is the only thing that deletes a photo; every dismissal (the
// Cancel button, Escape, a backdrop click, or navigating away, which unmounts
// this dialog) is the same no-op, because none of them call onConfirm. The
// dialog names the item, so a captured photo id can never be sent for the
// wrong one.
export function PhotoDeleteDialog({
  open,
  onOpenChange,
  itemName,
  onConfirm,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  itemName: string;
  onConfirm: () => Promise<void> | void;
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-[360px]">
        <DialogHeader>
          <DialogTitle>Delete this photo?</DialogTitle>
        </DialogHeader>
        <p className="text-sm text-muted-foreground">
          This photo of “{itemName}” is removed permanently. This cannot be
          undone.
        </p>
        <DialogFooter>
          <div className="flex w-full gap-2">
            <Button
              variant="ghost"
              className="h-11 flex-1"
              onClick={() => onOpenChange(false)}
            >
              Cancel
            </Button>
            <Button
              className="h-11 flex-1 bg-destructive text-white hover:bg-destructive/90"
              onClick={() => void onConfirm()}
            >
              Delete photo
            </Button>
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
