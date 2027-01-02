// A moldura de uma tela cujo corpo é o mesmo do computador e do tablet (CEL-18): topo com voltar e o corpo por baixo, sem o alto da
// casca. Entra por `lazy`, para o computador não baixar as peças do celular.
import { useNavigate, useRouter } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { Tela } from "./Tela";
import { Topo, type AcaoTopo } from "./Topo";
import "./pagina.css";

/** «Voltar» de uma tela aberta pelo Menu ou por um endereço: a tela anterior, ou o Início quando não há nenhuma. */
export function useVoltar() {
  const roteador = useRouter();
  const nav = useNavigate();
  return () => (window.history.length > 1 ? roteador.history.back() : void nav({ to: "/" }));
}

export default function MolduraCelular({ nome, titulo, acoes, classe = "", children }: { nome: string; titulo: string; acoes?: readonly [AcaoTopo?, AcaoTopo?]; classe?: string; children: ReactNode }) {
  const voltar = useVoltar();
  return (
    <div className={`cel-pag ${classe}`}>
      <Tela nome={nome} topo={<Topo titulo={titulo} aoVoltar={voltar} acoes={acoes} />}>
        {children}
      </Tela>
    </div>
  );
}
