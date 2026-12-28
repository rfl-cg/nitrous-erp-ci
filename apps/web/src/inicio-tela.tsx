// CEL-03: no celular o Início é outro desenho, em pedaço próprio; o Painel inteiro fica em `/painel`.
// Fica fora de `shell/` e `painel/` porque o roteador o importa (como `casca-celular-carga.ts`): `modo-ui` já está no JS inicial via `main.tsx`.
import { Suspense, type ComponentType } from "react";
import { useModoUI } from "./shell/modo-ui";

export const noCelular = () => document.documentElement.dataset.ui === "celular";

type LazyTela = ComponentType & { preload?: () => Promise<unknown> };

export function criarInicioTela(PainelTela: LazyTela, InicioCelularTela: LazyTela) {
  function InicioTela() {
    const celular = useModoUI() === "celular";
    return <Suspense fallback={null}>{celular ? <InicioCelularTela /> : <PainelTela />}</Suspense>;
  }
  InicioTela.preload = () => (noCelular() ? InicioCelularTela : PainelTela).preload?.() ?? Promise.resolve();
  return InicioTela;
}
