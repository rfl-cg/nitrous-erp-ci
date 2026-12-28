// Configurações de compras e auxiliares de estoque no celular (CEL-12):
// reaproveita todas as 6 seções de `Auxiliares.tsx` dentro do molde `Tela` + `Pilulas` com layout adaptado para toque.
import { useState } from "react";
import { doEndereco } from "../../../lib/filtro-endereco";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { CamposExtras } from "../../cadastros/Auxiliares";
import { CentrosCusto } from "../../comum/CentrosCusto";
import { ConfiguracoesEstoque, EmailsEstoque, MotivosPerdaEstoque, SituacoesEstoque, type AbaAuxiliarEstoque } from "../Auxiliares";
import "./estoque-celular.css";

const ABAS: { valor: AbaAuxiliarEstoque; rotulo: string }[] = [
  { valor: "situacoes", rotulo: "Situações de compras" },
  { valor: "extras", rotulo: "Campos extras" },
  { valor: "centros", rotulo: "Centros de custo" },
  { valor: "perdas", rotulo: "Motivos de perda" },
  { valor: "emails", rotulo: "Modelos de e-mail" },
  { valor: "config", rotulo: "Configurações" },
];

export default function AuxiliaresCelular() {
  const [aba, setAba] = useState<AbaAuxiliarEstoque>(() => {
    const a = doEndereco("aba") as AbaAuxiliarEstoque;
    return ABAS.some((x) => x.valor === a) ? a : "situacoes";
  });

  return (
    <div className="est-cel">
      <Tela nome={`estoque-auxiliares-${aba}`} topo={<Topo titulo="Configurações de compras" aoVoltar={() => window.history.back()} />}>
        <div className="est-pilulas">
          <Pilulas rotulo="Seções de configurações" valor={aba} aoEscolher={(v) => setAba(v as AbaAuxiliarEstoque)} opcoes={ABAS} />
        </div>
        <div className="est-aux-wrap">
          {aba === "situacoes" && <SituacoesEstoque />}
          {aba === "extras" && (
            <CamposExtras
              ENT={{ compra: "Compras", cotacao: "Cotações" }}
              perm="estoque.auxiliares"
              completo
              texto="Aparecem no cadastro de compras e de cotações, na impressão e na busca avançada."
              exemplo="Ex.: Nº do pedido do fornecedor, Centro de recebimento."
            />
          )}
          {aba === "centros" && (
            <CentrosCusto
              perm="estoque.auxiliares"
              cabecalho={
                <header>
                  <h2>Centros de custo</h2>
                  <p>Classificam as compras (ex.: Loja, Escritório, Manutenção). O Financeiro usa os mesmos.</p>
                </header>
              }
            />
          )}
          {aba === "perdas" && <MotivosPerdaEstoque />}
          {aba === "emails" && <EmailsEstoque />}
          {aba === "config" && <ConfiguracoesEstoque />}
        </div>
      </Tela>
    </div>
  );
}
