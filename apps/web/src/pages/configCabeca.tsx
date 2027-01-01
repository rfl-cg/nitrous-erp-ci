// CEL-17A (e 17B): o título de uma seção de Configurações. No celular é o `Topo` com «voltar»; no resto, o cabeçalho de sempre.
// Uma seção com cabeçalho próprio usa `<TituloDaSecao titulo="…" mesa={<o cabeçalho de hoje>} />`; quem usa `Head` já está coberto.
import { lazy, Suspense, type ReactNode } from "react";
import { useModoUI } from "../shell/modo-ui";

const CabecaConfigCelular = lazy(() => import("./celular/CabecaConfigCelular"));

export function TituloDaSecao({ titulo, mesa, children }: { titulo: string; mesa: ReactNode; children?: ReactNode }) {
  if (useModoUI() !== "celular") return <>{mesa}</>;
  return (
    <Suspense fallback={null}>
      <CabecaConfigCelular titulo={titulo}>{children}</CabecaConfigCelular>
    </Suspense>
  );
}
