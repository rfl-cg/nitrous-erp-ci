// CEL-17A: o alto de uma seção de Configurações no celular. «Voltar» leva ao grupo do índice (ou à lista de cima).
// Vale para todas as telas que usam `Head` (inclusive as do CEL-17B): os botões da tela descem para baixo do título.
import { useRouterState } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { useVoltarOu } from "../../lib/voltar";
import { Topo } from "../../ui/celular/Topo";
import { voltaDaSecao } from "../configGrupos";
import "./config-celular.css";

export default function CabecaConfigCelular({ titulo, children }: { titulo: string; children?: ReactNode }) {
  const caminho = useRouterState({ select: (s) => s.location.pathname });
  const voltar = useVoltarOu(voltaDaSecao(caminho));
  return (
    <div className="cel cfg-cel-topo" data-m14="">
      <Topo titulo={titulo} aoVoltar={voltar} />
      {children && <div className="actions cfg-cel-acoes">{children}</div>}
    </div>
  );
}
