import { X } from "@phosphor-icons/react";
import type { ReactNode } from "react";
import { useModoUI } from "../shell/modo-ui";
import { Drawer, Sheet } from "../ui/ui";

/**
 * Painel lateral no computador (como a prévia aprovada) e folha inferior no toque (padrão do mobile.md).
 * Reaproveita `Drawer` e `Sheet`: foco, Esc, voltar do navegador e teclado virtual já vêm deles.
 */
export function Camada({ open, onClose, titulo, children, rodape }: { open: boolean; onClose: () => void; titulo: string; children: ReactNode; rodape?: ReactNode }) {
  const toque = useModoUI() !== "desktop";
  if (toque) return <Sheet open={open} onClose={onClose} title={titulo} footer={rodape}>{children}</Sheet>;
  return (
    <Drawer open={open} onClose={onClose} label={titulo}>
      <div className="drawer-head"><div className="row1"><h2>{titulo}</h2><div className="tools"><button type="button" className="icon-btn" onClick={onClose} aria-label="Fechar"><X className="ic" /></button></div></div></div>
      <div className="drawer-body pn-cam">{children}</div>
      {rodape && <div className="drawer-foot">{rodape}</div>}
    </Drawer>
  );
}
