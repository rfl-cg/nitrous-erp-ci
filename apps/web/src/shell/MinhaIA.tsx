import { Modal } from "../ui/ui";
import MeuUsoIA from "../assistente-ia/MeuUsoIA";

/** Minha conta › IA (PERM-40): o uso da pessoa, de onde vêm os tetos e por quantos dias as conversas ficam guardadas. */
export default function MinhaIAModal({ open, onClose }: { open: boolean; onClose: () => void }) {
  return <Modal open={open} onClose={onClose} title="Inteligência artificial"><div data-testid="minha-ia"><MeuUsoIA /></div></Modal>;
}
