// RV-04: preferência do dock (posição e comportamento), salva na conta pela RV-09. Compartilhada pelo dock e pela opção do topo.
import { usePreferenciaUI, type PreferenciasUI } from "../lib/preferencias-ui";

export type PrefDock = NonNullable<PreferenciasUI["dock"]>;
export type LadoDock = PrefDock["posicao"];
export type ModoDock = PrefDock["modo"];

// Padrão (decisão 3 da docs/modulos/refinamento-visual.md): fixo, à esquerda, como sempre foi.
export const PADRAO: PrefDock = { modo: "fixo", posicao: "esquerda" };
export const LADOS: LadoDock[] = ["esquerda", "embaixo", "direita"];
export const MODOS: [ModoDock, string][] = [["fixo", "Fixo"], ["sempre_embaixo", "Sempre embaixo"], ["esconde", "Esconde e aparece"]];
export const ROTULO_LADO: Record<LadoDock, string> = { esquerda: "Esquerda", embaixo: "Embaixo", direita: "Direita" };
export const PARA_LADO: Record<LadoDock, string> = { esquerda: "a esquerda", embaixo: "baixo", direita: "a direita" };
export const TECLAS: Record<string, LadoDock> = { ArrowLeft: "esquerda", ArrowRight: "direita", ArrowDown: "embaixo" };

/** Onde o dock fica de fato: «sempre embaixo» usa embaixo; «esconde e aparece» sai da borda esquerda. */
export const ladoDe = (p: PrefDock): LadoDock => (p.modo === "sempre_embaixo" ? "embaixo" : p.modo === "esconde" ? "esquerda" : p.posicao);

// Mudança pedida pela pessoa (arrastar, setas, opções do topo): o dock anima e avisa.
// Mudança que chega da conta (outro aparelho, primeira leitura) só se aplica, sem movimento nem aviso.
export const sinal: { pedido: { origem?: { x: number; y: number } } | null; mostrarAoEsconder: boolean } = { pedido: null, mostrarAoEsconder: false };

export function useDock() {
  const [pref, definir, restaurar] = usePreferenciaUI("dock", PADRAO);
  // o aparelho pode guardar um valor velho ou estranho: fora da lista vale o padrão
  const modo: ModoDock = MODOS.some(([m]) => m === pref.modo) ? pref.modo : PADRAO.modo;
  const posicao: LadoDock = LADOS.includes(pref.posicao) ? pref.posicao : PADRAO.posicao;
  const atual: PrefDock = { modo, posicao };
  const lado = ladoDe(atual);
  const aplicar = (novo: PrefDock, origem?: { x: number; y: number }) => {
    if (ladoDe(novo) !== lado) sinal.pedido = { origem };
    if (novo.modo === "esconde" && modo !== "esconde") sinal.mostrarAoEsconder = true;
    definir(novo);
  };
  const voltarAoPadrao = () => {
    if (ladoDe(PADRAO) !== lado) sinal.pedido = {};
    restaurar();
  };
  return { modo, posicao, lado, aplicar, voltarAoPadrao };
}

