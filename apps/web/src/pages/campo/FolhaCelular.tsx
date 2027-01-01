// CEL-07: no celular (`data-ui="celular"`), abre o molde `Folha` (com arrasto 1:1); no computador e no tablet,
// mantém o `Sheet` de sempre sem alterar uma linha de estilo nem baixar o molde do celular no desktop.
import { lazy, Suspense, type ReactNode } from "react";
import { useModoUI } from "../../shell/modo-ui";
import { Sheet } from "../../ui/ui";

const FolhaLazy = lazy(() => import("../../ui/celular/Folha").then((m) => ({ default: m.Folha })));

export function FolhaCelular({ open, onClose, title, footer, children }: { open: boolean; onClose: () => void; title: string; footer?: ReactNode; children: ReactNode }) {
  const celular = useModoUI() === "celular";
  if (!celular) {
    return (
      <Sheet open={open} onClose={onClose} title={title} footer={footer}>
        {children}
      </Sheet>
    );
  }
  if (!open) return null;
  return (
    <Suspense fallback={<Sheet open={open} onClose={onClose} title={title} footer={footer}>{children}</Sheet>}>
      <FolhaLazy aberta={open} onFechar={onClose} titulo={title} rodape={footer}>
        {children}
      </FolhaLazy>
    </Suspense>
  );
}
