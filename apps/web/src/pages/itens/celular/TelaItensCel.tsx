// CEL-09B: moldura das telas de cadastro de itens no celular (topo com «voltar», título e abas). O conteúdo é de cada tela.
import { useNavigate } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { Tela } from "../../../ui/celular/Tela";
import { Topo, type TopoProps } from "../../../ui/celular/Topo";
import "../../../ui/celular/celular.css";
import "../../../ui/celular/formulario.css";
import "./itens-celular.css";
import "./precos-celular.css";

export type TelaItensCelProps = Pick<TopoProps, "titulo" | "subtitulo" | "aoTocarSubtitulo" | "acoes"> & {
  nome: string;
  abas?: ReactNode;
  rodape?: ReactNode;
  testid?: string;
  children: ReactNode;
};

/** Só o topo e as abas (dentro da `MolduraItens`, para o conteúdo que fica no mesmo lugar nas duas vistas). */
export function CabecaItensCel({ titulo, subtitulo, aoTocarSubtitulo, acoes, abas }: Pick<TelaItensCelProps, "titulo" | "subtitulo" | "aoTocarSubtitulo" | "acoes" | "abas">) {
  const nav = useNavigate();
  return (
    <div className="cel-cabeca">
      <Topo titulo={titulo} subtitulo={subtitulo} aoTocarSubtitulo={aoTocarSubtitulo} acoes={acoes} aoVoltar={() => void nav({ to: "/itens/produtos" })} />
      {abas}
    </div>
  );
}

export default function TelaItensCel({ nome, titulo, subtitulo, aoTocarSubtitulo, acoes, abas, rodape, testid, children }: TelaItensCelProps) {
  return (
    <div className="it-cel pr-cel">
      <Tela nome={nome} testid={testid} rodape={rodape} topo={<CabecaItensCel titulo={titulo} subtitulo={subtitulo} aoTocarSubtitulo={aoTocarSubtitulo} acoes={acoes} abas={abas} />}>
        {children}
      </Tela>
    </div>
  );
}
