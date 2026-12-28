// RV-04: preferência do dock (posição, comportamento e rótulos), salva na conta pela RV-09. Compartilhada pelo dock e pela opção do topo.
import { useEffect, useSyncExternalStore } from "react";
import { usePreferenciaUI, type PreferenciasUI } from "../lib/preferencias-ui";
import { gravarPref, lerPref } from "../lib/prefs-local";
import { useMe } from "../lib/session";
import { assinarTamanho, larguraEfetiva } from "../lib/tamanho-tela";

export type PrefDock = NonNullable<PreferenciasUI["dock"]>;
export type LadoDock = PrefDock["posicao"];
export type ModoDock = PrefDock["modo"];
export type RotulosDock = NonNullable<PrefDock["rotulos"]>;

/**
 * MENU-62: a partir desta largura efetiva (janela ÷ «Tamanho da tela») o dock lateral abre com os nomes. 1440 pega 1920 px a 100%
 * e a 125% e deixa 1366 px nos ícones: com nomes a página ainda fica com 1190 px ou mais, sem apertar as tabelas.
 */
export const LARGURA_COM_NOMES = 1440;
/** Dica deste aparelho para a primeira pintura, antes de saber quem é a pessoa (como a do Tamanho da tela). */
const DICA_ROTULOS = "nitrous:dock-rotulos";
const ehRotulos = (v: unknown): v is RotulosDock | null => v === null || v === "nomes" || v === "icones";

const assinarLargura = (aviso: () => void) => {
  window.addEventListener("resize", aviso);
  const sair = assinarTamanho(aviso);
  return () => {
    window.removeEventListener("resize", aviso);
    sair();
  };
};
const telaLarga = () => larguraEfetiva() >= LARGURA_COM_NOMES;

// Padrão (decisão 3 da docs/modulos/refinamento-visual.md): fixo, à esquerda, como sempre foi.
export const PADRAO: PrefDock = { modo: "fixo", posicao: "esquerda" };
export const LADOS: LadoDock[] = ["esquerda", "embaixo", "direita"];
export const MODOS: [ModoDock, string][] = [["fixo", "Fixo"], ["sempre_embaixo", "Sempre embaixo"], ["esconde", "Ocultação automática"]];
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
  // ausente = automático pela largura da tela
  const usuario = useMe().data?.user_id;
  const escolha = usuario ? (ehRotulos(pref.rotulos) ? pref.rotulos : undefined) : (lerPref<RotulosDock | null>(DICA_ROTULOS, null, ehRotulos) ?? undefined);
  useEffect(() => {
    if (usuario) gravarPref(DICA_ROTULOS, escolha ?? null);
  }, [usuario, escolha]);
  const larga = useSyncExternalStore(assinarLargura, telaLarga, () => false);
  const atual: PrefDock = { modo, posicao, ...(escolha ? { rotulos: escolha } : {}) };
  const lado = ladoDe(atual);
  // embaixo não há largura para nomes: fica só com os ícones
  const nomes = lado !== "embaixo" && (escolha ?? (larga ? "nomes" : "icones")) === "nomes";
  const aplicar = (novo: PrefDock, origem?: { x: number; y: number }) => {
    if (ladoDe(novo) !== lado) sinal.pedido = { origem };
    if (novo.modo === "esconde" && modo !== "esconde") sinal.mostrarAoEsconder = true;
    definir(novo);
  };
  const voltarAoPadrao = () => {
    if (ladoDe(PADRAO) !== lado) sinal.pedido = {};
    restaurar();
  };
  /** Grava a escolha de mostrar os nomes ao lado dos ícones (ou só os ícones) sem mexer na posição. */
  const rotular = (rotulos: RotulosDock) => aplicar({ ...atual, rotulos });
  return { modo, posicao, lado, nomes, escolha, atual, aplicar, rotular, voltarAoPadrao };
}

