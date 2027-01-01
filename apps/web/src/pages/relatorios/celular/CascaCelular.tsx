// Casca das telas de relatório que no celular reaproveitam o conteúdo da própria tela (envios agendados, lista e fontes dos
// relatórios personalizados): só mudam o topo e a largura.
import type { ReactNode } from "react";
import { Tela } from "../../../ui/celular/Tela";
import { Topo, type AcaoTopo } from "../../../ui/celular/Topo";
import "../relatorios.css";
import "./relatorios-celular.css";

export default function CascaCelular({ nome, titulo, aoVoltar, acao, testid, children }: { nome: string; titulo: string; aoVoltar: () => void; acao?: AcaoTopo; testid?: string; children: ReactNode }) {
  return (
    <div className="rel-raiz rel16-cel">
      <Tela nome={nome} testid={testid} topo={<Topo titulo={titulo} aoVoltar={aoVoltar} acoes={acao ? [acao] : undefined} />}>
        {children}
      </Tela>
    </div>
  );
}
