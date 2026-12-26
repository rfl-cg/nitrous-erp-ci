// Formulário comprido do celular (CEL-02), dividido em partes («Dados gerais», «Preços», «Estoque»): uma à vista por vez,
// trocando sem animação, com o salvar no pé. As partes seguem montadas, então nada do que foi digitado se perde.
// Só apresenta: os valores, a validação e a gravação são da tela, e o aviso de dados não salvos é o `useSaidaSegura`.
import { Warning } from "@phosphor-icons/react";
import type { ReactNode } from "react";
import { Tabs } from "../ui";
import { RodapeTarefa } from "./Barra";
import type { Falta } from "./passos";
import { Tela } from "./Tela";
import { Topo, type TopoProps } from "./Topo";
import "./celular.css";
import "./formulario.css";

export type Parte = {
  id: string;
  titulo: string;
  conteudo: ReactNode;
  /** A parte tem campo recusado: a aba avisa. */
  comErro?: boolean;
};

export type FormularioPartesProps = Pick<TopoProps, "titulo" | "subtitulo" | "aoVoltar" | "acoes"> & {
  nome: string;
  partes: readonly Parte[];
  atual: string;
  aoMudar: (id: string) => void;
  aoSalvar: () => void;
  rotuloSalvar?: string;
  salvando?: boolean;
  /** O que falta para salvar; `parte` é a aba onde o campo está. */
  falta?: (Falta & { parte?: string }) | null;
  /** O `useSaidaSegura(sujo)` da tela: aqui só se desenha a pergunta. */
  saida?: { node: ReactNode };
};

export function FormularioPartes({ nome, titulo, subtitulo, aoVoltar, acoes, partes, atual, aoMudar, aoSalvar, rotuloSalvar = "Salvar", salvando, falta, saida }: FormularioPartesProps) {
  const levar = falta && {
    texto: falta.texto,
    ir: () => {
      if (falta.parte) aoMudar(falta.parte);
      requestAnimationFrame(() => falta.ir()); // o campo pode estar numa parte que só agora aparece
    },
  };
  return (
    <Tela
      nome={nome}
      topo={<Topo titulo={titulo} subtitulo={subtitulo} aoVoltar={aoVoltar} acoes={acoes} />}
      rodape={<RodapeTarefa acao={{ rotulo: rotuloSalvar, aoTocar: aoSalvar, carregando: salvando, falta: levar }} />}
    >
      {partes.length > 1 && (
        <Tabs
          className="cel-partes"
          value={atual}
          onChange={aoMudar}
          items={partes.map((p) => ({
            value: p.id,
            label: p.comErro ? (
              <>
                <Warning aria-hidden="true" weight="fill" />
                {p.titulo}
                <span className="sr-only"> (há campo a corrigir)</span>
              </>
            ) : (
              p.titulo
            ),
          }))}
        />
      )}
      {partes.map((p) => (
        <div key={p.id} className="cel-parte" role="tabpanel" aria-label={p.titulo} hidden={p.id !== atual}>
          {p.conteudo}
        </div>
      ))}
      {saida?.node}
    </Tela>
  );
}
