// Assistente em etapas do celular (CEL-02), uma tela inteira por etapa. A etapa não avança enquanto faltar algo (o botão
// diz o quê e leva ao campo); voltar é sempre livre e não perde nada, porque as etapas visitadas seguem montadas.
// O «voltar» do aparelho volta uma etapa (uma camada por etapa, ui/layers); na primeira, sai da tela.
import { useEffect, useRef, useState, type ReactNode } from "react";
import { useModoUI } from "../../shell/modo-ui";
import { useLayer } from "../layers";
import { RodapeTarefa, type RodapeTarefaProps } from "./Barra";
import type { Falta } from "./passos";
import { Tela } from "./Tela";
import { Topo } from "./Topo";
import "./celular.css";
import "./formulario.css";

export type Passo = {
  id: string;
  titulo: string;
  conteudo: ReactNode;
  /** A primeira pendência desta etapa (ver `primeiraFalta`). */
  falta?: Falta | null;
};

export type PassosProps = {
  nome: string;
  titulo: string;
  passos: readonly Passo[];
  /** Índice da etapa à vista. */
  atual: number;
  aoMudar: (indice: number) => void;
  /** Sair do assistente (o voltar da primeira etapa). */
  aoVoltar: () => void;
  aoConcluir: () => void;
  rotuloConcluir: string;
  rotuloContinuar?: string;
  salvando?: boolean;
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

export function Passos({ nome, titulo, passos, atual, aoMudar, aoVoltar, aoConcluir, rotuloConcluir, rotuloContinuar = "Continuar", salvando, resumo, saida }: PassosProps) {
  const passo = passos[atual];
  const ultimo = atual === passos.length - 1;
  const [visitados, setVisitados] = useState<ReadonlySet<string>>(() => new Set([passo.id]));
  if (!visitados.has(passo.id)) setVisitados(new Set([...visitados, passo.id]));

  // etapa nova começa no alto; a que já se viu volta onde estava
  const rolagem = useRef(new Map<string, number>());
  const anterior = useRef(passo.id);
  const area = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (anterior.current === passo.id) return;
    anterior.current = passo.id;
    window.scrollTo(0, rolagem.current.get(passo.id) ?? 0);
    area.current?.focus({ preventScroll: true }); // o leitor de tela anuncia a etapa nova
  }, [passo.id]);
  const ir = (indice: number) => {
    rolagem.current.set(passo.id, window.scrollY);
    aoMudar(indice);
  };

  return (
    <Tela
      nome={nome}
      topo={<Topo titulo={titulo} subtitulo={`Etapa ${atual + 1} de ${passos.length} · ${passo.titulo}`} aoVoltar={atual ? () => ir(atual - 1) : aoVoltar} />}
      rodape={<RodapeTarefa resumo={resumo} acao={{ rotulo: ultimo ? rotuloConcluir : rotuloContinuar, aoTocar: ultimo ? aoConcluir : () => ir(atual + 1), carregando: salvando, falta: passo.falta }} />}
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
