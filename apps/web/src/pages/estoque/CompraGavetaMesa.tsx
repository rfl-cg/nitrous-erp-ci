// Conteúdo da gaveta da compra no computador e no tablet (extraído de Compras.tsx para manter o chunk dentro do teto).
import { ArrowUUpLeft, CreditCard, Package, PaperPlaneTilt, PencilSimple, Printer, Trash, X } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { imprimirDocumento } from "../../lib/documentos";
import { brl, dataHoraBR } from "../../lib/format";
import { n2, parseNum, qtd } from "../../lib/numeros";
import { api, useCan, usePodeImprimir } from "../../lib/session";
import { useReiniciarAoTrocar } from "../../lib/useReiniciarAoTrocar";
import { Anexos } from "../../ui/Anexos";
import { AprovacaoCaixa } from "../../ui/AprovacaoCaixa";
import { ErroCarregar, erroDoDetalhe } from "../../ui/ErroCarregar";
import { comUnidade, juntar, LinhaProduto } from "../../ui/LinhaProduto";
import { oculto } from "../../ui/Protegido";
import { SeloAssinaturaXML } from "../../ui/SeloAssinaturaXML";
import { Select } from "../../ui/ui";
import { AgendarRetorno } from "../agenda/AgendarRetorno";
import { TarefasDaConta } from "../agenda/TarefasDaConta";
import { ConferenciaNotaFaixa, type RotaCompra } from "./comprasRegras";
import { dataBRd, SituacaoSelo, useSituacoes } from "./comum";
import { DevolucaoCompraModal, DevolucoesDaCompra } from "./DevolucaoCompra";
import { EnviarPedidoModal, EnviosDoPedido, useEnviosPedido } from "./EnvioFornecedor";
import { PrevisaoDaCompra } from "./PrevisaoCompra";
import { ReceberCompraModal, RecebimentosDaCompra } from "./RecebimentoCompra";

type Props = {
  rota: RotaCompra;
  id: string;
  onClose: () => void;
  trocarSituacao: (id: string, situacao_id: string, versao: string) => Promise<void>;
  excluir: (ids: string[]) => Promise<void>;
};

export default function CompraGavetaMesa({ rota, id, onClose, trocarSituacao, excluir }: Props) {
  const can = useCan();
  const podeImp = usePodeImprimir()("estoque.compras");
  // erro-silencioso: erros das situações já aparecem no ErroApoio da lista de compras
  const situacoes = useSituacoes();
  const det = useQuery({
    queryKey: ["compra", id],
    queryFn: () => api.call(api.client.GET(`/${rota}/{id}` as "/compras-produtos/{id}", { params: { path: { id } } })),
  });
  const compraAberta = det.data;
  // erro-silencioso: só decide se o modal oferece «enviar de novo»; o histórico (EnviosDoPedido) avisa quando os envios não carregam
  const envios = useEnviosPedido(id, rota);
  const [devolvendo, setDevolvendo] = useState(false);
  const [enviandoPedido, setEnviandoPedido] = useState(false);
  const [recebendo, setRecebendo] = useState(false);

  useReiniciarAoTrocar(id, () => {
    setDevolvendo(false);
    setEnviandoPedido(false);
    setRecebendo(false);
  });

  return (
    <>
      {erroDoDetalhe(det) && <ErroCarregar q={det} oque="a compra" />}
      {compraAberta && (
        <>
          <div className="drawer-head">
            <div className="row1">
              <h2>Compra nº {compraAberta.numero}</h2>
              <SituacaoSelo s={compraAberta.situacao} />
              <div className="tools">
                {podeImp && (
                  <button className="icon-btn" onClick={() => imprimirDocumento()} aria-label="Imprimir">
                    <Printer className="ic" />
                  </button>
                )}
                <button className="icon-btn" onClick={onClose} aria-label="Fechar">
                  <X className="ic" />
                </button>
              </div>
            </div>
            <SeloAssinaturaXML verificacao={compraAberta.verificacao_xml} motivo />
            {compraAberta.conferencia && <ConferenciaNotaFaixa c={compraAberta.conferencia} />}
            <p>
              {compraAberta.fornecedor_nome} · emissão {dataBRd(compraAberta.data_emissao)}
              {compraAberta.nfe_numero && ` · NF-e ${compraAberta.nfe_numero}`}
            </p>
          </div>
          <div className="drawer-body">
            <AprovacaoCaixa tipo="compra" alvoId={compraAberta.id} />
            {/* tetos-57: o pagamento no ato desta compra, quando passa do teto do dia */}
            <AprovacaoCaixa tipo="pagamento" alvoId={compraAberta.id} soTeto />
            <div className="sec">
              <h3>Situação</h3>
              <Select
                value={compraAberta.situacao.id}
                onChange={(e) => void trocarSituacao(compraAberta.id, e.target.value, compraAberta.atualizado_em)}
                options={(situacoes.data ?? []).map((s) => ({ value: s.id, label: s.nome }))}
                aria-label="Alterar situação"
                disabled={!can("estoque.compras.editar")}
              />
              <small className="lanca" style={{ display: "block", marginTop: 6 }}>
                {compraAberta.estoque_lancado ? <b>Estoque lançado na {compraAberta.loja_nome}</b> : "Esta situação não lança estoque"}
              </small>
            </div>
            <div className="sec">
              <ul className="lp-lista" aria-label={`Itens da compra nº ${compraAberta.numero}`}>
                {compraAberta.itens.map((it, i) => {
                  const oculta = compraAberta.quantidades_ocultas && it.tipo === "produto";
                  return (
                    <LinhaProduto
                      key={i}
                      foto={it.foto_id}
                      nome={it.nome}
                      secundaria={juntar(it.detalhes, oculta && `${it.unidade} · quantidade oculta (conferência cega)`)}
                      colunas={oculta ? [{ titulo: "Total", valor: "—" }] : [
                        { titulo: "Quantidade", valor: comUnidade(qtd(it.quantidade), it.unidade) },
                        { titulo: "Preço", valor: brl(it.custo_unit) },
                        { titulo: "Total", valor: brl(it.subtotal) },
                      ]}
                    >
                      {(parseNum(it.desconto) > 0 || parseNum(it.fator) > 1 || parseNum(it.rateio) > 0) && (
                        <div className="lp-extra">
                          {parseNum(it.desconto) > 0 && <span>Desconto: {brl(it.desconto)}</span>}
                          {parseNum(it.fator) > 1 && <span>Embalagem com {qtd(it.fator)}</span>}
                          {parseNum(it.rateio) > 0 && <span>+ {brl(it.rateio)} de frete e impostos no custo</span>}
                        </div>
                      )}
                    </LinhaProduto>
                  );
                })}
              </ul>
            </div>
            {!compraAberta.quantidades_ocultas && (
              <div className="sec">
                <div className="totals">
                  <span>Itens</span>
                  <span className="num">{brl(compraAberta.total_itens)}</span>
                  {parseNum(compraAberta.frete) > 0 && (
                    <>
                      <span>Frete{!compraAberta.frete_soma && " (fora do total)"}</span>
                      <span className="num">{brl(compraAberta.frete)}</span>
                    </>
                  )}
                  {parseNum(compraAberta.impostos) > 0 && (
                    <>
                      <span>Impostos{!compraAberta.impostos_soma && " (fora do total)"}</span>
                      <span className="num">{brl(compraAberta.impostos)}</span>
                    </>
                  )}
                  {parseNum(compraAberta.desconto) > 0 && (
                    <>
                      <span>Desconto</span>
                      <span className="num">{compraAberta.desconto_tipo === "percentual" ? `${n2(compraAberta.desconto)}%` : brl(compraAberta.desconto)}</span>
                    </>
                  )}
                  <span className="t">Total</span>
                  <span className="t num">{brl(compraAberta.total)}</span>
                </div>
              </div>
            )}
            {!compraAberta.quantidades_ocultas && (
              <div className="sec">
                <h3>Pagamento · {compraAberta.forma_pagamento === "parcelado" ? "parcelado" : "à vista"}</h3>
                <ul className="mini-list">
                  {compraAberta.parcelas.map((p) => (
                    <li key={p.numero}>
                      <span>
                        {p.numero}/{compraAberta.parcelas.length}
                      </span>
                      <span>{dataBRd(p.vencimento)}</span>
                      <b className="num">{brl(p.valor)}</b>
                    </li>
                  ))}
                </ul>
              </div>
            )}
            {compraAberta.antecipacao_parcial && (
              <div className="sec" data-testid="antecipacao-parcial">
                <h3>ICMS antecipação parcial</h3>
                <p className="muted" style={{ margin: "0 0 6px" }}>
                  Compra de {compraAberta.antecipacao_parcial.uf_origem} para revenda ({compraAberta.antecipacao_parcial.base_legal.split(";")[0]}).
                </p>
                <ul className="mini-list">
                  <li><span>Base (mercadorias sujeitas)</span><b className="num">{brl(compraAberta.antecipacao_parcial.base)}</b></li>
                  <li><span>Alíquota interna</span><b className="num">{n2(compraAberta.antecipacao_parcial.aliquota_interna)}%</b></li>
                  <li><span>{compraAberta.antecipacao_parcial.estimado ? "ICMS destacado estimado (sem XML da compra; deduzido)" : "ICMS destacado na nota (deduzido)"}</span><b className="num">{brl(compraAberta.antecipacao_parcial.icms_destacado)}</b></li>
                  {parseNum(compraAberta.antecipacao_parcial.reducao_pct) > 0 && (
                    <li><span>Redução ME/EPP, só se pago até o vencimento</span><b className="num">{n2(compraAberta.antecipacao_parcial.reducao_pct)}%</b></li>
                  )}
                  <li><span>Devido nesta compra</span><b className="num" data-testid="antecipacao-devido">{brl(compraAberta.antecipacao_parcial.devido)}</b></li>
                </ul>
                <p style={{ margin: "6px 0 0" }}>
                  Conta a pagar do mês {compraAberta.antecipacao_parcial.competencia.slice(5)}/{compraAberta.antecipacao_parcial.competencia.slice(0, 4)}: <b className="num">{brl(compraAberta.antecipacao_parcial.total_do_mes)}</b>, vence em {dataBRd(compraAberta.antecipacao_parcial.vencimento)} (DAE {compraAberta.antecipacao_parcial.codigo_receita}).
                </p>
              </div>
            )}
            {(compraAberta.observacoes || compraAberta.observacoes_internas) && (
              <div className="sec">
                <h3>Observações</h3>
                {compraAberta.observacoes && <p style={{ margin: "0 0 6px", whiteSpace: "pre-wrap" }}>{compraAberta.observacoes}</p>}
                {compraAberta.observacoes_internas && <p className="muted" style={{ margin: 0, whiteSpace: "pre-wrap" }}>{compraAberta.observacoes_internas}</p>}
              </div>
            )}
            <EnviosDoPedido compraId={compraAberta.id} rota={rota} />
            {rota === "compras-produtos" && <PrevisaoDaCompra compraId={compraAberta.id} />}
            {rota === "compras-produtos" && <RecebimentosDaCompra compraId={compraAberta.id} recebimento={compraAberta.recebimento} />}
            {rota === "compras-produtos" && <DevolucoesDaCompra compraId={compraAberta.id} temNotaOrigem={Boolean(compraAberta.nfe_chave)} />}
            <div className="sec" data-testid="compra-anexos">
              <h3>Anexos</h3>
              <Anexos entidade="compra" id={compraAberta.id} podeEditar={can("estoque.compras.editar")} vazio="Nenhum anexo. Armazene aqui a nota do fornecedor, o boleto e o comprovante." />
            </div>
            <TarefasDaConta origemTipo="compra" origemId={compraAberta.id} />
            <div className="sec muted" style={{ fontSize: 12 }}>
              Cadastrada em {dataHoraBR(compraAberta.criado_em)}
            </div>
          </div>
          <div className="drawer-foot">
            <AgendarRetorno tipo="tarefa" origemTipo="compra" origemId={compraAberta.id} titulo={`Tarefa sobre a compra nº ${compraAberta.numero}`} />
            {can("financeiro.pagar.ver") && (compraAberta.situacao.lancamento === "financeiro" || compraAberta.situacao.lancamento === "estoque_financeiro") && (
              <Link to="/financeiro/contas-a-pagar" search={{ origem: "compra", origem_id: compraAberta.id } as never} className="btn" data-testid="ver-no-financeiro">
                <CreditCard className="ic" />
                Ver no financeiro
              </Link>
            )}
            {can("estoque.compras.editar") && !compraAberta.quantidades_ocultas && !oculto(compraAberta, "custo") && (
              <button className="btn" onClick={() => setEnviandoPedido(true)} data-testid="enviar-ao-fornecedor">
                <PaperPlaneTilt className="ic" />
                Enviar ao fornecedor
              </button>
            )}
            {rota === "compras-produtos" && !compraAberta.estoque_lancado && compraAberta.recebimento !== "recebida" && compraAberta.situacao.lancamento !== "estoque" && compraAberta.situacao.lancamento !== "estoque_financeiro" && can("estoque.compras.editar") && (
              <button className="btn" onClick={() => setRecebendo(true)} data-testid="receber-compra">
                <Package className="ic" />
                Receber mercadoria
              </button>
            )}
            {rota === "compras-produtos" && (compraAberta.estoque_lancado || compraAberta.tem_recebimento) && can("estoque.compras.devolver") && (
              <button className="btn" onClick={() => setDevolvendo(true)} data-testid="devolver-ao-fornecedor">
                <ArrowUUpLeft className="ic" />
                Devolver ao fornecedor
              </button>
            )}
            {can("estoque.compras.excluir") && compraAberta.situacao.permite_edicao && !compraAberta.tem_devolucao && !compraAberta.tem_recebimento && (
              <button className="btn" onClick={() => void excluir([compraAberta.id])}>
                <Trash className="ic" />
                Excluir
              </button>
            )}
            {can("estoque.compras.editar") && compraAberta.situacao.permite_edicao && !compraAberta.quantidades_ocultas && !compraAberta.tem_devolucao && !compraAberta.tem_recebimento && (
              <Link to={`/estoque/${rota}/$id/editar`} params={{ id: compraAberta.id }} className="btn primary">
                <PencilSimple className="ic" />
                Editar
              </Link>
            )}
          </div>
        </>
      )}
      {compraAberta && <EnviarPedidoModal compraId={id} rota={rota} numero={compraAberta.numero} jaEnviado={(envios.data?.length ?? 0) > 0} open={enviandoPedido} onClose={() => setEnviandoPedido(false)} />}
      <ReceberCompraModal compraId={id} open={recebendo} onClose={() => setRecebendo(false)} />
      <DevolucaoCompraModal temNotaOrigem={Boolean(compraAberta?.nfe_chave)} compraId={id} open={devolvendo} onClose={() => setDevolvendo(false)} />
    </>
  );
}
