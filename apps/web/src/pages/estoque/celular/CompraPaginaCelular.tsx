// Página da compra no celular (CEL-10, desenho `venda`): fornecedor, situação, alçada, itens em LinhaProduto, totais,
// pagamento, ICMS antecipação, envios, previsão, recebimentos, devoluções, anexos e tarefas. Uma ação principal no pé
// por estado e as demais em «Mais ações».
import { ArrowUUpLeft, CalendarCheck, CaretDown, Check, CreditCard, DotsThreeVertical, Package, PaperPlaneTilt, PencilSimple, Printer, Trash } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { imprimirDocumento } from "../../../lib/documentos";
import { brl, dataHoraBR } from "../../../lib/format";
import { OQUE } from "../../../lib/nomes-apoio";
import { n2, parseNum, qtd } from "../../../lib/numeros";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { api, useCan, usePodeImprimir } from "../../../lib/session";
import { useReiniciarAoTrocar } from "../../../lib/useReiniciarAoTrocar";
import { Anexos } from "../../../ui/Anexos";
import { AprovacaoCaixa } from "../../../ui/AprovacaoCaixa";
import { RodapeTarefa, type AcaoPrincipal, type AcaoSecundaria } from "../../../ui/celular/Barra";
import { EsqueletoLista, SemConexao } from "../../../ui/celular/Estados";
import { FolhaDeAcoes, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { Secao } from "../../../ui/celular/Secao";
import { Tela } from "../../../ui/celular/Tela";
import { Topo, type AcaoTopo } from "../../../ui/celular/Topo";
import { ErroApoio, ErroCarregar, erroDoDetalhe } from "../../../ui/ErroCarregar";
import { useLayer } from "../../../ui/layers";
import { comUnidade, juntar, LinhaProduto } from "../../../ui/LinhaProduto";
import { oculto } from "../../../ui/Protegido";
import { SeloAssinaturaXML } from "../../../ui/SeloAssinaturaXML";
import { Button, Empty, Select } from "../../../ui/ui";
import { AgendarRetorno } from "../../agenda/AgendarRetorno";
import { TarefasDaConta } from "../../agenda/TarefasDaConta";
import { ConferenciaNotaFaixa, type RotaCompra } from "../comprasRegras";
import { dataBRd, SituacaoSelo, useSituacoes } from "../comum";
import { DevolucaoCompraModal, DevolucoesDaCompra } from "../DevolucaoCompra";
import { EnviarPedidoModal, EnviosDoPedido, useEnviosPedido } from "../EnvioFornecedor";
import { PrevisaoDaCompra } from "../PrevisaoCompra";
import { ReceberCompraModal, RecebimentosDaCompra } from "../RecebimentoCompra";
import "../estoque.css";
import "./compras-celular.css";

function Recolhivel({ titulo, aberta: inicio = false, children }: { titulo: string; aberta?: boolean; children: ReactNode }) {
  const [montada, setMontada] = useState(inicio);
  return (
    <details
      className="cel-cartao cmp-recolhivel"
      open={inicio || undefined}
      onToggle={(e) => {
        if (e.currentTarget.open) setMontada(true);
      }}
    >
      <summary>
        {titulo}
        <CaretDown aria-hidden="true" />
      </summary>
      {montada && <div className="cmp-recolhivel-corpo">{children}</div>}
    </details>
  );
}

type Props = {
  rota: RotaCompra;
  id: string;
  aoVoltar: () => void;
  trocarSituacao: (id: string, situacao_id: string, versao: string) => Promise<void>;
  excluir: (ids: string[]) => Promise<void>;
};

export function CompraPaginaCelular({ rota, id, aoVoltar, trocarSituacao, excluir }: Props) {
  const can = useCan();
  const podeImp = usePodeImprimir()("estoque.compras");
  const nav = useNavigate();
  const situacoes = useSituacoes();
  const det = useQuery({
    queryKey: ["compra", id],
    queryFn: () => api.call(api.client.GET(`/${rota}/{id}` as "/compras-produtos/{id}", { params: { path: { id } } })),
  });
  // erro-silencioso: só decide se o modal oferece «enviar de novo»; o histórico (EnviosDoPedido) avisa quando os envios não carregam
  const envios = useEnviosPedido(id, rota);
  const [devolvendo, setDevolvendo] = useState(false);
  const [enviandoPedido, setEnviandoPedido] = useState(false);
  const [recebendo, setRecebendo] = useState(false);
  const [agendando, setAgendando] = useState(false);
  const [folha, setFolha] = useState<"" | "mais" | "situacao">("");
  const fecharFolha = (qual: typeof folha) => () => setFolha((x) => (x === qual ? "" : x));

  // o «voltar» do aparelho e Esc fecham folha/modal primeiro e só depois voltam para a lista
  const camadaRef = useRef<HTMLDivElement>(null);
  useLayer(true, camadaRef, aoVoltar, false, true);

  useLayoutEffect(() => {
    window.scrollTo(0, 0);
  }, [id]);

  useReiniciarAoTrocar(id, () => {
    setDevolvendo(false);
    setEnviandoPedido(false);
    setRecebendo(false);
    setAgendando(false);
    setFolha("");
  });

  const c = det.data;
  const semRede = !c && (det.isPaused || (det.isError && ehErroDeRede(det.error)));
  if (!c || erroDoDetalhe(det)) {
    return (
      <div className="cmp-cel" ref={camadaRef}>
        <Tela nome={`compra:${id}`} topo={<Topo titulo="Compra" aoVoltar={aoVoltar} />}>
          {semRede ? (
            <>
              <SemConexao detalhe="Os dados da compra aparecem quando a conexão voltar." />
              <Button type="button" className="cel-bt alto" onClick={() => void det.refetch()}>
                Tentar novamente
              </Button>
            </>
          ) : det.isLoading ? (
            <EsqueletoLista />
          ) : erroDoDetalhe(det) ? (
            <ErroCarregar q={det} oque="a compra" />
          ) : (
            <Empty title="Compra não encontrada" action={<button type="button" className="btn" onClick={aoVoltar}>Voltar</button>} />
          )}
        </Tela>
      </div>
    );
  }

  const podeReceber =
    rota === "compras-produtos" &&
    !c.estoque_lancado &&
    c.recebimento !== "recebida" &&
    c.situacao.lancamento !== "estoque" &&
    c.situacao.lancamento !== "estoque_financeiro" &&
    can("estoque.compras.editar");
  const podeEditar = can("estoque.compras.editar") && c.situacao.permite_edicao && !c.quantidades_ocultas && !c.tem_devolucao && !c.tem_recebimento;
  const podeEnviar = can("estoque.compras.editar") && !c.quantidades_ocultas && !oculto(c, "custo");
  const podeDevolver = rota === "compras-produtos" && (c.estoque_lancado || c.tem_recebimento) && can("estoque.compras.devolver");
  const podeFinanceiro = can("financeiro.pagar.ver") && (c.situacao.lancamento === "financeiro" || c.situacao.lancamento === "estoque_financeiro");
  const podeExcluir = can("estoque.compras.excluir") && c.situacao.permite_edicao && !c.tem_devolucao && !c.tem_recebimento;
  const abrirEdicao = () => void nav({ to: `/estoque/${rota}/$id/editar`, params: { id: c.id } });
  const abrirFinanceiro = () => void nav({ to: "/financeiro/contas-a-pagar", search: { origem: "compra", origem_id: c.id } as never });

  // Uma ação preenchida no pé por estado: Receber > Editar > Devolver > Enviar > Financeiro
  type AcaoTela = { id: string; rotulo: string; icone: typeof Package; aoTocar: () => void | Promise<unknown>; testid?: string };
  const principal: AcaoTela | undefined = podeReceber
    ? { id: "receber", rotulo: "Receber mercadoria", icone: Package, aoTocar: () => setRecebendo(true), testid: "receber-compra" }
    : podeDevolver
      ? { id: "devolver", rotulo: "Devolver ao fornecedor", icone: ArrowUUpLeft, aoTocar: () => setDevolvendo(true), testid: "devolver-ao-fornecedor" }
      : podeEditar
        ? { id: "editar", rotulo: "Editar", icone: PencilSimple, aoTocar: abrirEdicao }
        : podeEnviar
          ? { id: "enviar", rotulo: "Enviar ao fornecedor", icone: PaperPlaneTilt, aoTocar: () => setEnviandoPedido(true), testid: "enviar-ao-fornecedor" }
          : podeFinanceiro
            ? { id: "financeiro", rotulo: "Ver no financeiro", icone: CreditCard, aoTocar: abrirFinanceiro, testid: "ver-no-financeiro" }
            : undefined;

  const secundaria: AcaoTela | undefined =
    podeEnviar && principal?.id !== "enviar"
      ? { id: "enviar", rotulo: "Enviar ao fornecedor", icone: PaperPlaneTilt, aoTocar: () => setEnviandoPedido(true), testid: "enviar-ao-fornecedor" }
      : podeDevolver && principal?.id !== "devolver"
        ? { id: "devolver", rotulo: "Devolver ao fornecedor", icone: ArrowUUpLeft, aoTocar: () => setDevolvendo(true), testid: "devolver-ao-fornecedor" }
        : podeFinanceiro && principal?.id !== "financeiro"
          ? { id: "financeiro", rotulo: "Ver no financeiro", icone: CreditCard, aoTocar: abrirFinanceiro, testid: "ver-no-financeiro" }
          : undefined;

  const mais: AcaoDaFolha[] = [
    ...(can("estoque.compras.editar") ? [{ rotulo: "Alterar situação", icone: Check, aoTocar: () => setFolha("situacao") }] : []),
    ...(podeEnviar && principal?.id !== "enviar" && secundaria?.id !== "enviar" ? [{ rotulo: "Enviar ao fornecedor", icone: PaperPlaneTilt, aoTocar: () => setEnviandoPedido(true) }] : []),
    ...(podeDevolver && principal?.id !== "devolver" && secundaria?.id !== "devolver" ? [{ rotulo: "Devolver ao fornecedor", icone: ArrowUUpLeft, aoTocar: () => setDevolvendo(true) }] : []),
    ...(podeFinanceiro && principal?.id !== "financeiro" && secundaria?.id !== "financeiro" ? [{ rotulo: "Ver no financeiro", icone: CreditCard, aoTocar: abrirFinanceiro }] : []),
    ...(can("agenda.editar") ? [{ rotulo: "Agendar tarefa", icone: CalendarCheck, aoTocar: () => setAgendando(true) }] : []),
    ...(podeImp ? [{ rotulo: "Imprimir", icone: Printer, aoTocar: () => imprimirDocumento() }] : []),
    ...(podeExcluir ? [{ rotulo: "Excluir compra", icone: Trash, perigo: true, aoTocar: () => void excluir([c.id]) }] : []),
  ];

  const acoesTopo: [AcaoTopo?, AcaoTopo?] = [
    podeEditar && principal?.id !== "editar" ? { rotulo: "Editar compra", icone: PencilSimple, aoTocar: abrirEdicao } : undefined,
    mais.length > 0 ? { rotulo: "Mais ações", icone: DotsThreeVertical, aoTocar: () => setFolha("mais") } : undefined,
  ];

  const acaoRodape: AcaoPrincipal | undefined = principal && {
    id: principal.id,
    testid: principal.testid,
    rotulo: principal.rotulo,
    icone: principal.icone,
    aoTocar: principal.aoTocar,
  };
  const secRodape: AcaoSecundaria | undefined = secundaria && {
    testid: secundaria.testid,
    rotulo: secundaria.rotulo,
    icone: secundaria.icone,
    aoTocar: secundaria.aoTocar,
  };

  const subtitulo = [`Emissão ${dataBRd(c.data_emissao)}`, c.nfe_numero && `NF-e\u00a0${c.nfe_numero}`, c.loja_nome].filter(Boolean).join(" · ");
  const recebimentoTexto = c.recebimento === "em_parte" ? "Recebida parcialmente" : c.recebimento === "recebida" ? "Recebida" : null;

  return (
    <div className="cmp-cel" ref={camadaRef} data-testid="compra-pagina-celular">
      <Tela
        nome={`compra:${c.id}`}
        topo={<Topo titulo={`Compra nº\u00a0${c.numero}`} subtitulo={subtitulo} aoVoltar={aoVoltar} acoes={acoesTopo} />}
        rodape={acaoRodape ? <RodapeTarefa secundaria={secRodape} acao={acaoRodape} /> : undefined}
      >
        <section className="cel-cartao cmp-cartao">
          <div className="cmp-cartao-topo">
            <h2>{c.fornecedor_nome}</h2>
            <SituacaoSelo s={c.situacao} />
          </div>
          <p className="cmp-mudo">
            {c.estoque_lancado ? <b>Estoque lançado na {c.loja_nome}</b> : "Esta situação não lança estoque"}
          </p>
          {recebimentoTexto && (
            <div className="cmp-selos">
              <span className={`status ${c.recebimento === "recebida" ? "s-ok" : "s-wait"}`}>{recebimentoTexto}</span>
            </div>
          )}
          {can("estoque.compras.editar") && (
            <div className="cmp-campo-linha">
              <span>Alterar situação</span>
              <Select
                value={c.situacao.id}
                onChange={(e) => void trocarSituacao(c.id, e.target.value, c.atualizado_em)}
                options={(situacoes.data ?? []).map((s) => ({ value: s.id, label: s.nome }))}
                aria-label="Alterar situação"
              />
            </div>
          )}
        </section>

        <SeloAssinaturaXML verificacao={c.verificacao_xml} motivo />
        {c.conferencia && <ConferenciaNotaFaixa c={c.conferencia} />}
        <AprovacaoCaixa tipo="compra" alvoId={c.id} />
        {/* tetos-57: o pagamento no ato desta compra, quando passa do teto do dia */}
        <AprovacaoCaixa tipo="pagamento" alvoId={c.id} soTeto />
        <ErroApoio consultas={[[situacoes, OQUE.situacoes]]} />

        <Secao titulo={`Itens da compra (${c.itens.length})`}>
          <div className="cel-cartao">
            {/* Foto sem ação de toque: CEL-09A plugará o visualizador compartilhado na junção do lote */}
            <ul className="lp-lista" aria-label={`Itens da compra nº ${c.numero}`}>
              {c.itens.map((it, i) => {
                const oculta = c.quantidades_ocultas && it.tipo === "produto";
                const semCusto = !it.custo_unit;
                return (
                  <LinhaProduto
                    key={i}
                    foto={it.foto_id}
                    nome={it.nome}
                    secundaria={juntar(it.detalhes, oculta && `${it.unidade} · quantidade oculta (conferência cega)`)}
                    colunas={
                      oculta
                        ? [{ titulo: "Total", valor: "—" }]
                        : [
                            { titulo: "Quantidade", valor: comUnidade(qtd(it.quantidade), it.unidade) },
                            !semCusto && { titulo: "Preço", valor: brl(it.custo_unit) },
                            { titulo: "Total", valor: semCusto ? "—" : brl(it.subtotal) },
                          ]
                    }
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
        </Secao>

        {!c.quantidades_ocultas && !oculto(c, "custo") && c.total && (
          <dl className="cel-cartao cmp-cartao cmp-totais">
            <div>
              <dt>Itens</dt>
              <dd>{brl(c.total_itens)}</dd>
            </div>
            {parseNum(c.frete) > 0 && (
              <div>
                <dt>Frete{!c.frete_soma && " (fora do total)"}</dt>
                <dd>{brl(c.frete)}</dd>
              </div>
            )}
            {parseNum(c.impostos) > 0 && (
              <div>
                <dt>Impostos{!c.impostos_soma && " (fora do total)"}</dt>
                <dd>{brl(c.impostos)}</dd>
              </div>
            )}
            {parseNum(c.desconto) > 0 && (
              <div>
                <dt>Desconto</dt>
                <dd>− {c.desconto_tipo === "percentual" ? `${n2(c.desconto)}%` : brl(c.desconto)}</dd>
              </div>
            )}
            <div className="cmp-total-linha">
              <dt>Total</dt>
              <dd>{brl(c.total)}</dd>
            </div>
          </dl>
        )}

        {!c.quantidades_ocultas && c.parcelas.length > 0 && (
          <Secao titulo="Pagamento" resumo={c.forma_pagamento === "parcelado" ? "Parcelado" : "À vista"}>
            <div className="cel-cartao">
              <ul className="cmp-parc-lista">
                {c.parcelas.map((p) => (
                  <li key={p.numero}>
                    <div className="cmp-parc-info">
                      <strong>Parcela {p.numero} de {c.parcelas.length}</strong>
                    </div>
                    <div className="cmp-parc-val">
                      <strong>{p.valor ? brl(p.valor) : "—"}</strong>
                      <small>{dataBRd(p.vencimento)}</small>
                    </div>
                  </li>
                ))}
              </ul>
            </div>
          </Secao>
        )}

        {c.antecipacao_parcial && (
          <section className="cel-cartao cmp-cartao" data-testid="antecipacao-parcial">
            <h3>ICMS antecipação parcial</h3>
            <p className="cmp-mudo">
              Compra de {c.antecipacao_parcial.uf_origem} para revenda ({c.antecipacao_parcial.base_legal.split(";")[0]}).
            </p>
            <dl className="cmp-totais">
              <div><dt>Base (mercadorias sujeitas)</dt><dd>{brl(c.antecipacao_parcial.base)}</dd></div>
              <div><dt>Alíquota interna</dt><dd>{n2(c.antecipacao_parcial.aliquota_interna)}%</dd></div>
              <div><dt>{c.antecipacao_parcial.estimado ? "ICMS destacado estimado (deduzido)" : "ICMS destacado na nota (deduzido)"}</dt><dd>{brl(c.antecipacao_parcial.icms_destacado)}</dd></div>
              {parseNum(c.antecipacao_parcial.reducao_pct) > 0 && (
                <div><dt>Redução ME/EPP</dt><dd>{n2(c.antecipacao_parcial.reducao_pct)}%</dd></div>
              )}
              <div className="cmp-total-linha"><dt>Devido nesta compra</dt><dd data-testid="antecipacao-devido">{brl(c.antecipacao_parcial.devido)}</dd></div>
            </dl>
            <p className="cmp-mudo">
              Conta a pagar do mês {c.antecipacao_parcial.competencia.slice(5)}/{c.antecipacao_parcial.competencia.slice(0, 4)}: <b className="num">{brl(c.antecipacao_parcial.total_do_mes)}</b>, vence em {dataBRd(c.antecipacao_parcial.vencimento)} (DAE {c.antecipacao_parcial.codigo_receita}).
            </p>
          </section>
        )}

        {(c.observacoes || c.observacoes_internas) && (
          <Recolhivel titulo="Observações" aberta>
            {c.observacoes && <p className="cmp-pre">{c.observacoes}</p>}
            {c.observacoes_internas && <p className="cmp-pre cmp-mudo">{c.observacoes_internas}</p>}
          </Recolhivel>
        )}

        <div className="cel-cartao cmp-cartao">
          <EnviosDoPedido compraId={c.id} rota={rota} />
          {rota === "compras-produtos" && <PrevisaoDaCompra compraId={c.id} />}
          {rota === "compras-produtos" && <RecebimentosDaCompra compraId={c.id} recebimento={c.recebimento} />}
          {rota === "compras-produtos" && <DevolucoesDaCompra compraId={c.id} temNotaOrigem={Boolean(c.nfe_chave)} />}
        </div>

        <section className="cel-cartao cmp-cartao" data-testid="compra-anexos">
          <h3>Anexos</h3>
          <Anexos entidade="compra" id={c.id} podeEditar={can("estoque.compras.editar")} vazio="Nenhum anexo. Armazene aqui a nota do fornecedor, o boleto e o comprovante." />
        </section>

        <Recolhivel titulo="Tarefas">
          <TarefasDaConta origemTipo="compra" origemId={c.id} />
        </Recolhivel>

        <p className="cmp-mudo" style={{ fontSize: 12, paddingInline: 4 }}>
          Cadastrada em {dataHoraBR(c.criado_em)}
        </p>

        <FolhaDeAcoes aberta={folha === "mais"} onFechar={fecharFolha("mais")} acoes={mais} />
        <FolhaDeAcoes
          aberta={folha === "situacao"}
          titulo="Alterar situação"
          onFechar={fecharFolha("situacao")}
          acoes={(situacoes.data ?? []).map((s) => ({
            rotulo: s.nome,
            icone: s.id === c.situacao.id ? Check : undefined,
            aoTocar: () => {
              if (s.id !== c.situacao.id) void trocarSituacao(c.id, s.id, c.atualizado_em);
            },
          }))}
        />

        {agendando && (
          <AgendarRetorno
            tipo="tarefa"
            origemTipo="compra"
            origemId={c.id}
            titulo={`Tarefa sobre a compra nº ${c.numero}`}
            aberto={agendando}
            onFechar={() => setAgendando(false)}
          />
        )}
        <EnviarPedidoModal compraId={c.id} rota={rota} numero={c.numero} jaEnviado={(envios.data?.length ?? 0) > 0} open={enviandoPedido} onClose={() => setEnviandoPedido(false)} />
        <ReceberCompraModal compraId={c.id} open={recebendo} onClose={() => setRecebendo(false)} />
        <DevolucaoCompraModal temNotaOrigem={Boolean(c.nfe_chave)} compraId={c.id} open={devolvendo} onClose={() => setDevolvendo(false)} />
      </Tela>
    </div>
  );
}
