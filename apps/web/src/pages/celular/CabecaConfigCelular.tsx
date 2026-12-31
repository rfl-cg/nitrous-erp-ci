// CEL-17A: o alto de uma seção de Configurações no celular. «Voltar» leva ao grupo do índice (ou à lista de cima).
// Vale para todas as telas que usam `Head` (inclusive as do CEL-17B): os botões da tela descem para baixo do título.
import { useNavigate, useRouterState } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { Topo } from "../../ui/celular/Topo";
import { voltaDaSecao } from "../configGrupos";
import "./config-celular.css";

export default function CabecaConfigCelular({ titulo, children }: { titulo: string; children?: ReactNode }) {
  const caminho = useRouterState({ select: (s) => s.location.pathname });
  const nav = useNavigate();
  return (
    <div className="cel cfg-cel-topo" data-m14="">
      <Topo titulo={titulo} aoVoltar={() => void nav(voltaDaSecao(caminho) as never)} />
      {children && <div className="actions cfg-cel-acoes">{children}</div>}
    </div>
  );
}
