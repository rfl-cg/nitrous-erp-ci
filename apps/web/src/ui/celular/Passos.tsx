// Assistente em etapas do celular (CEL-02), uma tela inteira por etapa. A etapa não avança enquanto faltar algo (o botão
// diz o quê e leva ao campo); voltar é sempre livre e não perde nada, porque as etapas visitadas seguem montadas.
// Vale para tudo o que veio antes: se uma etapa anterior deixar de estar completa (item excluído na revisão), o botão diz
// o que falta e leva de volta a ela.
// O «voltar» do aparelho volta uma etapa (uma camada por etapa, ui/layers); na primeira, sai da tela.
import { useEffect, useRef, useState, type ReactNode } from "react";
import { useModoUI } from "../../shell/modo-ui";
import { historicoAssentado, useLayer } from "../layers";
import { RodapeTarefa, type RodapeTarefaProps } from "./Barra";
import { passoAlcancavel, type Falta } from "./passos";
import { Tela } from "./Tela";
import { Topo, type TopoProps } from "./Topo";
import { useRolagemPorParte } from "./useRolagemPorParte";
import "./celular.css";
import "./formulario.css";

export type Passo = {
  id: string;
  titulo: string;
  conteudo: ReactNode;
  /** A primeira pendência desta etapa (ver `primeiraFalta`). */
  falta?: Falta | null;
  /** No lugar de «Continuar»: nome do botão principal desta etapa. */
  rotulo?: string;
  /** Antes de avançar (gravar o rascunho). Devolvendo a promessa, o rodapé fica ocupado; quem muda `atual` é ela. */
  aoContinuar?: () => Promise<unknown>;
  /** Ação ao lado da principal só nesta etapa. */
  secundaria?: RodapeTarefaProps["secundaria"];
};

export type PassosProps = Pick<TopoProps, "acoes"> & {
  nome: string;
  titulo: string;
  passos: readonly Passo[];
  /** Índice da etapa à vista. */
  atual: number;
  aoMudar: (indice: number) => void;
  /** Sair do assistente (o voltar da primeira etapa). */
  aoVoltar: () => void;
  /** Devolvendo uma promessa, o rodapé fica ocupado até ela terminar. */
  aoConcluir: () => void | Promise<unknown>;
  rotuloConcluir: string;
  testidConcluir?: string;
  rotuloContinuar?: string;
  salvando?: boolean;
  /** No botão enquanto grava; padrão «Salvando…». */
  rotuloSalvando?: string;
  resumo?: RodapeTarefaProps["resumo"];
  /** O `useSaidaSegura(sujo)` da tela: aqui só se desenha a pergunta. */
  saida?: { node: ReactNode };
};

/** Uma entrada no histórico por etapa adiantada: o «voltar» do aparelho desce uma. */
function VoltaDaEtapa({ aoVoltar }: { aoVoltar: () => void }) {
  const ref = useRef<HTMLSpanElement>(null);
  const toque = useModoUI() !== "desktop";
  useLayer(true, ref, aoVoltar, false, toque);
  return <span ref={ref} hidden />;
}

export function Passos({ nome, titulo, acoes, passos, atual, aoMudar, aoVoltar, aoConcluir, rotuloConcluir, testidConcluir, rotuloContinuar = "Continuar", salvando, rotuloSalvando, resumo, saida }: PassosProps) {
  const passo = passos[atual];
  const ultimo = atual === passos.length - 1;
  const [visitados, setVisitados] = useState<ReadonlySet<string>>(() => new Set([passo.id]));
  if (!visitados.has(passo.id)) setVisitados(new Set([...visitados, passo.id]));

  const guardarRolagem = useRolagemPorParte(passo.id);
  const anterior = useRef(passo.id);
  const area = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (anterior.current === passo.id) return;
    anterior.current = passo.id;
    area.current?.focus({ preventScroll: true }); // o leitor de tela anuncia a etapa nova
  }, [passo.id]);
  const ir = (indice: number) => {
    guardarRolagem();
    aoMudar(indice);
  };

  // a primeira pendência até a etapa à vista; sendo de uma anterior, o botão leva até ela e só então ao campo
  const pendente = passoAlcancavel(passos.map((p) => Boolean(p.falta)), 0, atual);
  const devendo = passos[pendente].falta;
  const falta =
    devendo && pendente < atual
      ? {
          texto: devendo.texto,
          ir: () => {
            ir(pendente);
            // o «voltar» das etapas desfeitas mexe no histórico (e na rolagem) depois: só então vale ir ao campo
            void historicoAssentado().then(() => requestAnimationFrame(() => devendo.ir()));
          },
        }
      : devendo;

  return (
    <Tela
      nome={nome}
      topo={<Topo titulo={titulo} subtitulo={`Etapa ${atual + 1} de ${passos.length} · ${passo.titulo}`} aoVoltar={atual ? () => ir(atual - 1) : aoVoltar} acoes={acoes} />}
      rodape={<RodapeTarefa resumo={resumo} secundaria={passo.secundaria} acao={{ id: passo.id, testid: ultimo ? testidConcluir : undefined, rotulo: passo.rotulo ?? (ultimo ? rotuloConcluir : rotuloContinuar), aoTocar: ultimo ? aoConcluir : (passo.aoContinuar ?? (() => ir(atual + 1))), carregando: salvando, rotuloCarregando: rotuloSalvando, falta }} />}
    >
      {passos.slice(1, atual + 1).map((p, i) => (
        <VoltaDaEtapa key={p.id} aoVoltar={() => ir(i)} />
      ))}
      {passos.map(
        (p) =>
          visitados.has(p.id) && (
            <div key={p.id} ref={p.id === passo.id ? area : undefined} className="cel-parte" role="group" aria-label={p.titulo} tabIndex={-1} hidden={p.id !== passo.id}>
              {p.conteudo}
            </div>
          ),
      )}
      {saida?.node}
    </Tela>
  );
}
