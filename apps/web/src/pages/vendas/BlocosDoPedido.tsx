// Os blocos de um orçamento ou de uma venda. A tela do computador os mostra em abas; a do celular, em seções (CEL-06).
// Cada bloco consulta o que é só dele, então a consulta só acontece quando ele aparece.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useState } from "react";
import type { Schemas } from "@nitrous/api-client";
import { rotuloAcaoPedido } from "../../lib/auditoria-rotulos";
import { msgErroSimples } from "../../lib/erro";
import { useFormatosGerais } from "../../lib/gerais";
import { brl, dataHoraBR, formatDoc, iniciais, plural } from "../../lib/format";
import { useImagemProtegida } from "../../lib/imagem";
import { linkWeb } from "../../lib/links";
import { n2, parseNum, qtd, virgula } from "../../lib/numeros";
import { api, useCan, useMe } from "../../lib/session";
import { ErroCarregar, ErroOpcoes, estadoDaLista } from "../../ui/ErroCarregar";
import { comUnidade, juntar, LinhaProduto } from "../../ui/LinhaProduto";
import { LinkPublico } from "../../ui/LinkPublico";
import { Mencionar, useMencoes } from "../../ui/Mencionar";
import { Spinner, useToast } from "../../ui/ui";
import type { AcoesDoPedido } from "./acoesDaVenda";
import { dataBRd, ETAPA, SituacaoSelo, type Etapa } from "./comum";
import { LinkVisto } from "./LinkVisto";
import { Copy, QrCode } from "@phosphor-icons/react";

type Pedido = Schemas["Pedido"];

// GER-01: o que o gerente liberou, em palavras.
const REGRA_LIBERADA: Record<string, string> = {
  desconto: "desconto",
  preco_travado: "preço bloqueado",
  parcelas: "máximo de parcelas",
  pedido_minimo: "pedido mínimo",
  forma: "forma de pagamento",
  tabela: "tabela de preço",
  abaixo_custo: "venda abaixo do custo",
  alcada: "alçada de aprovação",
  limite_credito: "limite de crédito",
  limite: "limite de valor",
};
const REGRA_EM_REAIS = new Set(["pedido_minimo", "preco_travado", "limite_credito"]);
const textoLiberacao = (regra: string, valorRef: string) => {
  const nome = REGRA_LIBERADA[regra] ?? regra;
  if (!valorRef) return nome;
  if (regra === "desconto") return `desconto de ${virgula(valorRef).replace("%", " %")}`;
  return `${nome}: ${REGRA_EM_REAIS.has(regra) ? `R$ ${n2(valorRef)}` : valorRef}`;
};

/** LX-11: a foto da fachada colhida quando o cliente assinou na tela do vendedor. */
export function FotoAssinatura({ origem }: { origem: string }) {
  // o suporte não baixa a foto (a rota é fechada para ele): a tela diz isso em vez de «não foi possível carregar»
  const suporte = !!useMe().data?.suporte;
  const { url, erro } = useImagemProtegida(origem, { ativo: !suporte });
  return (
    <div className="ped-card reveal" data-testid="pedido-foto-assinatura">
      <small className="muted">Foto da fachada (assinatura)</small>
      <div style={{ marginTop: 8 }}>
        {suporte ? <p className="muted">O suporte não vê a foto da fachada.</p> : url ? <img src={url} alt="Fachada do cliente na assinatura" style={{ display: "block", maxWidth: "100%", maxHeight: 320, borderRadius: 8 }} /> : erro ? <p className="muted">Não foi possível carregar a foto.</p> : <Spinner />}
      </div>
    </div>
  );
}

export function DadosDoPedido({ etapa, d, sit, convertido }: { etapa: Etapa; d: Pedido; sit: Pedido["situacao"]; convertido: boolean }) {
  return (
    <>
      <dl className="kv-l">
        <dt>Situação</dt>
        <dd>
          <SituacaoSelo s={sit} />
        </dd>
        <dt>Cliente</dt>
        <dd>{d.cliente_nome || "Consumidor"}</dd>
        <dt>Vendedor</dt>
        <dd>{d.vendedor_nome || "—"}</dd>
        <dt>Previsão de entrega</dt>
        <dd>{d.prazo_entrega ? dataBRd(d.prazo_entrega) : "—"}</dd>
        {etapa === "orcamento" && d.validade && (
          <>
            <dt>Validade</dt>
            <dd>{d.validade}</dd>
          </>
        )}
        {etapa === "orcamento" && d.validade_ate && (
          <>
            <dt>Válido até</dt>
            <dd data-testid="validade-ate">
              {dataBRd(d.validade_ate)}
              {d.vence_em_dias != null && !convertido && (d.vencido ? <span className="pill-t vencido"> Vencido há {Math.abs(d.vence_em_dias)} {plural(Math.abs(d.vence_em_dias), "dia", "dias")}</span> : <small className="muted"> · vence em {d.vence_em_dias} {plural(d.vence_em_dias, "dia", "dias")}</small>)}
            </dd>
          </>
        )}
        {(d.liberacoes ?? []).length > 0 && (
          <>
            <dt>Liberado por</dt>
            <dd data-testid="ver-liberacoes">
              {(d.liberacoes ?? []).map((l, i) => (
                <div key={i}>
                  {l.liberado_por} <small className="muted">({textoLiberacao(l.regra, l.valor_ref)})</small>
                </div>
              ))}
            </dd>
          </>
        )}
        {etapa === "orcamento" && d.motivo_perda && (
          <>
            <dt>Motivo da perda</dt>
            <dd data-testid="motivo-perda">{d.motivo_perda}</dd>
          </>
        )}
        <dt>Canal de venda</dt>
        <dd>{d.canal_nome || "—"}</dd>
        <dt>Loja</dt>
        <dd>{d.loja_nome}</dd>
        {etapa === "venda" && (
          <>
            <dt>Estoque</dt>
            <dd>{d.estoque_lancado ? "Baixado" : "Não baixado"}</dd>
          </>
        )}
      </dl>
      <small className="muted" style={{ display: "block", marginTop: 12 }}>
        Atualizado em {dataHoraBR(d.atualizado_em)}
      </small>
    </>
  );
}

export function CartaoDoLink({ etapa, id, d, a }: { etapa: Etapa; id: string; d: Pedido; a: AcoesDoPedido }) {
  const can = useCan();
  const E = ETAPA[etapa];
  const link = linkWeb(d.link);
  return (
    <>
      <small className="muted">{etapa === "venda" ? "Link de cobrança" : "Link da proposta"}</small>
      {link && (
        <div className="link-card" style={{ marginTop: 6 }}>
          <a href={linkWeb(d.link)} target="_blank" rel="noopener" data-testid="link-pedido">
            {link.replace(/^https?:\/\//, "")}
          </a>
          <div className="tools">
            <button className="icon-btn" onClick={a.janelas.abrirQr} aria-label="QR code">
              <QrCode className="ic" />
            </button>
            <button className="icon-btn" onClick={a.copiarLink} aria-label="Copiar link">
              <Copy className="ic" />
            </button>
          </div>
        </div>
      )}
      <LinkPublico tipo={etapa} id={id} pode={can(`${E.perm}.editar`)} aoMudar={a.recarregar} />
      <LinkVisto etapa={etapa} id={id} />
    </>
  );
}

export function BlocoCliente({ d }: { d: Pedido }) {
  const clienteId = d.cliente_id;
  const cliente = useQuery({ queryKey: ["cliente-do-pedido", clienteId], enabled: !!clienteId, queryFn: () => api.call(api.client.GET("/clientes/{id}", { params: { path: { id: clienteId ?? "" } } })), retry: false }); // `enabled` garante o id; o `?? ""` só satisfaz o tipo
  return (
    <>
      <div style={{ display: "flex", gap: 14, alignItems: "flex-start" }}>
        <div className="big-avatar">{iniciais(d.cliente_fantasia || d.cliente_nome || "Consumidor")}</div>
        <dl className="kv-l" style={{ flex: 1 }}>
          <dt>Razão social</dt>
          <dd>{d.cliente_nome || "Consumidor (cliente não identificado)"}</dd>
          <dt>Nome</dt>
          <dd>{d.cliente_fantasia || "—"}</dd>
          <dt>CPF/CNPJ</dt>
          <dd>{d.cliente_documento ? formatDoc(d.cliente_documento) : "—"}</dd>
          <dt>Telefone</dt>
          <dd>{d.cliente_telefone || "—"}</dd>
          <dt>E-mail</dt>
          <dd>{d.cliente_email || "—"}</dd>
        </dl>
      </div>
      {d.cliente_id && (
        <Link to="/cadastros/clientes/$id" params={{ id: d.cliente_id }} className="btn" style={{ marginTop: 12 }}>
          Visualizar cliente
        </Link>
      )}
      {(d.endereco_entrega || (cliente.data as { enderecos?: { logradouro?: string; numero?: string; bairro?: string; cidade?: string; uf?: string; cep?: string }[] } | undefined)?.enderecos?.length) && (
        <div style={{ marginTop: 16 }}>
          <h3 style={{ fontSize: 13, margin: "0 0 6px" }}>{d.endereco_entrega ? "Endereço de entrega" : "Endereço"}</h3>
          {(() => {
            const e = d.endereco_entrega ?? (cliente.data as { enderecos: { logradouro?: string; numero?: string; bairro?: string; cidade?: string; uf?: string; cep?: string }[] }).enderecos[0];
            return (
              <p className="muted" style={{ margin: 0 }}>
                {[e.logradouro, e.numero].filter(Boolean).join(", ")} {e.bairro && `· ${e.bairro}`} · {e.cidade}/{e.uf} {e.cep && `· CEP ${e.cep}`}
              </p>
            );
          })()}
        </div>
      )}
      {!d.endereco_entrega && <ErroOpcoes q={cliente} oque="o endereço do cliente" />}
    </>
  );
}

/** `noCelular`: os totais ficam num cartão próprio e a etiqueta separa sozinha, sem o «·» que sobrava na quebra da linha. */
export function BlocoItens({ d, noCelular }: { d: Pedido; noCelular?: boolean }) {
  const fmt = useFormatosGerais();
  return (
    <>
      <ul className="lp-lista" aria-label="Itens">
        {d.itens.map((it, i) => {
          const etiquetas = [it.tabela_nome && <span className="pill-t">{it.tabela_nome}</span>, it.tipo === "servico" && <span className="pill-t">serviço</span>];
          const textos = [
            it.codigo,
            it.detalhes,
            it.preco_origem && it.preco_origem !== "manual" && <span data-testid="preco-origem">{it.preco_origem}</span>,
            parseNum(it.desconto_promocao) > 0 && <span data-testid="promocao-origem">{it.promocao_origem || "Promoção"} (− {brl(it.desconto_promocao)})</span>,
            parseNum(it.desconto_cupom) > 0 && <span data-testid="cupom-linha">Cupom (− {brl(it.desconto_cupom)})</span>,
            it.lotes.length > 0 && <span data-testid="lotes-da-linha">Lote {it.lotes.map((x) => `${x.codigo} (${qtd(x.quantidade)})`).join(" + ")}</span>,
          ];
          const texto = juntar(...textos);
          return (
          <LinhaProduto
            key={i}
            foto={it.foto_id}
            nome={<b>{it.nome}</b>}
            // as etiquetas ficam na segunda linha: no nome longo, o corte em duas linhas as levaria junto
            secundaria={
              noCelular && etiquetas.some(Boolean) ? (
                <>
                  {etiquetas[0]} {etiquetas[1]} {texto}
                </>
              ) : (
                juntar(...etiquetas, ...textos)
              )
            }
            colunas={[
              { titulo: "Quantidade", valor: comUnidade(fmt.qtd(it.quantidade), it.unidade) },
              { titulo: "Preço", valor: fmt.valorUnit(it.valor_unit) },
              { titulo: "Total", valor: brl(it.subtotal) },
            ]}
          >
            {(it.embalagem_fator || parseNum(it.desconto) > 0 || d.custo_visivel) && (
              <div className="lp-extra">
                {it.embalagem_fator && (
                  <span data-testid="embalagem-da-linha">
                    Embalagem: {qtd(it.embalagem_quantidade)} {it.embalagem_sigla}, {brl(it.embalagem_valor)} cada
                  </span>
                )}
                {parseNum(it.desconto) > 0 && <span>Desconto: {it.desconto_tipo === "percentual" ? `${n2(it.desconto)}%` : brl(it.desconto)}</span>}
                {d.custo_visivel && (
                  <span>
                    Custo: {fmt.valorUnit(it.custo_unit)} (total {brl(it.custo_total)})
                  </span>
                )}
                {d.custo_visivel && it.margem_pct && (
                  <span className={it.abaixo_custo ? "abaixo-custo" : undefined} data-testid="margem-linha">
                    Lucro: {brl(it.lucro)} · Margem {n2(it.margem_pct)}%{it.abaixo_custo && " · abaixo do custo"}
                  </span>
                )}
              </div>
            )}
          </LinhaProduto>
          );
        })}
      </ul>
      {!noCelular && <div className="tot-line">
        <span>
          Itens · <b>{d.itens.length}</b>
        </span>
        {d.custo_visivel && (
          <span>
            Custo <b className="num">{brl(d.custo_total)}</b>
          </span>
        )}
        {d.custo_visivel && d.margem_pct && (
          <span data-testid="margem-total">
            Lucro <b className="num">{brl(d.lucro)}</b> · Margem <b className="num">{n2(d.margem_pct)}%</b>
            {d.itens_sem_custo > 0 && <small className="muted"> ({d.itens_sem_custo} sem custo)</small>}
          </span>
        )}
        <span>
          Total <b className="num">{brl(parseNum(d.total_produtos) + parseNum(d.total_servicos))}</b>
        </span>
      </div>}
    </>
  );
}

export const CONDICAO = { sem: "Sem condição de pagamento", avista: "À vista", parcelado: "Parcelado" } as const;

export function Parcelas({ d }: { d: Pedido }) {
  return d.parcelas.map((pc) => (
    <div className="it-card" key={pc.numero}>
      <div>
        <b>{pc.forma_nome || "Forma não informada"}</b>
        <span className="pill-t">{d.parcelas.length === 1 ? "Parcela única" : `${pc.numero}/${d.parcelas.length}`}</span>
        <div className="meta">
          <span>Vencimento: {dataBRd(pc.vencimento)}</span>
          {pc.vale_codigo && <span>Vale-compra: {pc.vale_codigo}</span>}
          {pc.observacao && <span>{pc.observacao}</span>}
          {pc.plano_conta_nome && <span>Plano de contas: {pc.plano_conta_nome}</span>}
        </div>
      </div>
      <b className="num">{brl(pc.valor)}</b>
    </div>
  ));
}

export function BlocoPagamento({ d }: { d: Pedido }) {
  return (
    <>
      <div className="top" style={{ display: "flex", justifyContent: "space-between", paddingBottom: 12, borderBottom: "1px solid var(--border)" }}>
        <div style={{ display: "flex", gap: 24 }}>
          <div>
            <small className="muted">Produtos</small>
            <div className="num">{brl(d.total_produtos)}</div>
          </div>
          <div>
            <small className="muted">Serviços</small>
            <div className="num">{brl(d.total_servicos)}</div>
          </div>
        </div>
        <div className="valor num" style={{ fontSize: 24, fontWeight: 600 }}>
          {brl(d.total)}
        </div>
      </div>
      <dl className="kv-l" style={{ marginTop: 10 }}>
        <dt>Frete</dt>
        <dd>{brl(d.frete)}</dd>
        <dt>Desconto</dt>
        <dd>{brl(d.desconto_valor)}</dd>
        {parseNum(d.desconto_promocoes) > 0 && (
          <>
            <dt>Desconto promocional</dt>
            <dd data-testid="ver-desconto-promocional">{brl(d.desconto_promocoes)}</dd>
          </>
        )}
        {d.cupom_codigo && (
          <>
            <dt>Cupom {d.cupom_codigo}</dt>
            <dd data-testid="ver-cupom">{brl(d.desconto_cupom)}</dd>
          </>
        )}
        <dt>Condição</dt>
        <dd>{CONDICAO[d.condicao]}</dd>
      </dl>
      {d.parcelas.length > 0 && (
        <>
          <h3 style={{ fontSize: 14, margin: "18px 0 8px" }}>Parcelas</h3>
          <Parcelas d={d} />
        </>
      )}
    </>
  );
}

export function BlocoDevolucoes({ id }: { id: string }) {
  const devolucoes = useQuery({ queryKey: ["/devolucoes", "pedido", id], queryFn: () => api.call(api.client.GET("/vendas/{id}/devolucoes", { params: { path: { id } } })) });
  return (
    <>
      {estadoDaLista(devolucoes, false) === "erro" ? (
        <ErroCarregar q={devolucoes} oque="as trocas e devoluções" />
      ) : (devolucoes.data ?? []).length === 0 ? (
        <p className="muted">Nenhuma troca ou devolução desta venda.</p>
      ) : (
        (devolucoes.data ?? []).map((x) => (
          <div className="it-card" key={x.id}>
            <div>
              <Link to="/vendas/devolucoes" search={{ devolucao: x.id } as never}>
                <b>{x.tipo === "troca" ? "Troca" : "Devolução"} nº {x.codigo}</b>
              </Link>
              <span className="pill-t">{x.destino === "vale" ? `vale ${x.vale_codigo}` : "dinheiro"}</span>
              <div className="meta">
                <span>{dataHoraBR(x.devolvido_em)}</span>
              </div>
            </div>
            <b className="num">{brl(x.valor)}</b>
          </div>
        ))
      )}
    </>
  );
}

export function BlocoComissao({ d }: { d: Pedido }) {
  return (
    parseNum(d.comissao_pct) > 0 ? (
      <dl className="kv-l">
        <dt>Vendedor</dt>
        <dd>{d.vendedor_nome}</dd>
        <dt>Comissão</dt>
        <dd>{n2(d.comissao_pct)}%</dd>
        <dt>Base (total da venda)</dt>
        <dd>{brl(d.total)}</dd>
        <dt>Valor da comissão</dt>
        <dd data-testid="comissao">{brl(d.comissao_valor)}</dd>
      </dl>
    ) : (
      <div className="empty" style={{ padding: 24 }}>
        <b>Sem comissão</b>
        <br />
        {d.vendedor_nome ? `${d.vendedor_nome} não tem comissão no cadastro.` : "Esta venda não tem vendedor."}
      </div>
    )
  );
}

export function BlocoEnvios({ etapa, id }: { etapa: Etapa; id: string }) {
  const E = ETAPA[etapa];
  const envios = useQuery({ queryKey: ["pedido-envios", id], queryFn: () => api.call(api.client.GET(`${E.api}/{id}/envios` as "/vendas/{id}/envios", { params: { path: { id } } })) });
  return (
    estadoDaLista(envios, false) === "erro" ? (
      <ErroCarregar q={envios} oque="os envios" />
    ) : (envios.data ?? []).length === 0 ? (
      <div className="empty" style={{ padding: 24 }}>
        <b>Ainda não há envios.</b>
        <br />O histórico de mensagens enviadas {etapa === "venda" ? "desta venda" : "deste orçamento"} aparece aqui.
      </div>
    ) : (
      <ul className="timeline-v">
        {(envios.data ?? []).map((e) => (
          <li key={e.id}>
            <b>{{ email: "E-mail", whatsapp: "WhatsApp", sms: "SMS" }[e.canal]}</b> para {e.destino || "—"} {e.status === "falhou" && <span style={{ color: "var(--danger)" }}>· falhou: {e.erro}</span>}
            {e.status === "retido" && <span style={{ color: "var(--danger)" }} data-testid="envio-retido">· retido, não enviado: {e.erro}</span>}
            {e.assunto && <small>{e.assunto}</small>}
            <small>
              {dataHoraBR(e.criado_em)} · {e.automatico ? "automático (situação)" : e.ator_nome}
            </small>
          </li>
        ))}
      </ul>
    )
  );
}

export function BlocoHistorico({ etapa, id }: { etapa: Etapa; id: string }) {
  const E = ETAPA[etapa];
  const eventos = useQuery({ queryKey: ["pedido-eventos", id], queryFn: () => api.call(api.client.GET(`${E.api}/{id}/eventos` as "/vendas/{id}/eventos", { params: { path: { id } } })) });
  return (
    <>
      <h3 style={{ fontSize: 14, margin: "0 0 12px" }}>Histórico {etapa === "venda" ? "da venda" : "do orçamento"}</h3>
      {estadoDaLista(eventos, false) === "erro" && <ErroCarregar q={eventos} oque="o histórico" />}
      <ul className="timeline-v">
        {(eventos.data ?? []).map((e) => {
          const det = (e.dados ?? {}) as Record<string, unknown>;
          const sitTxt = det.para ? ` para ${String(det.para)}` : det.situacao && typeof det.situacao === "object" ? ` (situação: ${String((det.situacao as { para: string }).para)})` : "";
          return (
            <li key={e.id}>
              <b title={rotuloAcaoPedido(e.acao).codigo}>
                O documento {rotuloAcaoPedido(e.acao).texto}
                {e.acao === "situacao_alterada" && sitTxt}
                {e.acao === "assinado" && det.nome ? ` (${String(det.nome)})` : ""}
                {e.acao === "aprovacao_rejeitada" && det.motivo ? `: ${String(det.motivo)}` : ""}
                {e.acao === "venda_gerada" && ` nº ${String(det.numero_venda)}`}
                {e.acao === "limite_liberado" && det.liberado_por ? ` (${String(det.liberado_por)})` : ""}
                {e.acao === "liberacao_gerente" && det.liberado_por ? `: ${String(det.liberado_por)} (${textoLiberacao(String(det.regra), String(det.valor_ref ?? ""))})` : ""}
              </b>
              <small>
                {e.ator_nome || "Sistema"} · {dataHoraBR(e.criado_em)}
              </small>
            </li>
          );
        })}
      </ul>
    </>
  );
}

/**
 * O comentário em escrita fica na tela (e não no bloco), para não se perder ao trocar de aba ou recolher a seção.
 * `aberta`: as anotações e quem pode ser mencionado só são buscados com o bloco à vista.
 */
export function useAnotacoesDoPedido(etapa: Etapa, id: string, aberta: boolean) {
  const E = ETAPA[etapa];
  const qc = useQueryClient();
  const toast = useToast();
  const [texto, setTexto] = useState("");
  // erro-silencioso: devolvida a BlocoAnotacoes (Ver.tsx e PaginaDoCelular.tsx), que exibe ErroCarregar
  const anotacoes = useQuery({ queryKey: ["pedido-anotacoes", id], enabled: aberta, queryFn: () => api.call(api.client.GET(`${E.api}/{id}/anotacoes` as "/vendas/{id}/anotacoes", { params: { path: { id } } })) });
  const mencoes = useMencoes("pedido", id, aberta);
  const anotar = async () => {
    if (!texto.trim()) return;
    try {
      await api.call(api.client.POST(`${E.api}/{id}/anotacoes` as "/vendas/{id}/anotacoes", { params: { path: { id } }, body: { texto, mencoes: mencoes.citados(texto).map((p) => p.id) } }));
      setTexto("");
      qc.invalidateQueries({ queryKey: ["pedido-anotacoes", id] });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível salvar o comentário."), "erro");
    }
  };
  return { anotacoes, mencoes, texto, setTexto, anotar };
}

export function BlocoAnotacoes({ a }: { a: ReturnType<typeof useAnotacoesDoPedido> }) {
  const { anotacoes, mencoes, texto, setTexto, anotar } = a;
  return (
    <>
      <h3 style={{ fontSize: 14, margin: "0 0 4px" }}>Anotações</h3>
      <small className="muted">Comentários da equipe sobre este registro.</small>
      <div style={{ marginTop: 12 }}>
        {estadoDaLista(anotacoes, false) === "erro" && <ErroCarregar q={anotacoes} oque="as anotações" />}
        {(anotacoes.data ?? []).map((a) => (
          <div className="coment" key={a.id}>
            <div className="av">{iniciais(a.ator_nome || "?")}</div>
            <div>
              <b>{a.ator_nome}</b> <small className="muted">{dataHoraBR(a.criado_em)}</small>
              <div style={{ whiteSpace: "pre-wrap" }}>{a.texto}</div>
            </div>
          </div>
        ))}
      </div>
      <div style={{ display: "flex", gap: 8, marginTop: 12 }}>
        <textarea rows={2} value={texto} onChange={(e) => setTexto(e.target.value)} placeholder="Adicionar comentário…" aria-label="Adicionar comentário" style={{ flex: 1 }} onKeyDown={(e) => (e.ctrlKey || e.metaKey) && e.key === "Enter" && anotar()} />
        <button className="btn primary" onClick={anotar} disabled={!texto.trim()}>
          Comentar
        </button>
      </div>
      <Mencionar m={mencoes} texto={texto} mudar={setTexto} />
    </>
  );
}

/** A assinatura e os textos do documento. */
export function ExtrasDoPedido({ etapa, id, d }: { etapa: Etapa; id: string; d: Pedido }) {
  const E = ETAPA[etapa];
  return (
    <>
      {d.assinatura?.texto && <p role="status">{d.assinatura.texto}</p>}
      {d.assinatura?.tem_foto && <FotoAssinatura origem={`${E.api}/${id}/assinatura-presencial/foto`} />}
      {(d.observacoes || d.observacoes_internas || d.introducao) && (
        <div className="ped-card reveal">
          {d.introducao && etapa === "orcamento" && (
            <>
              <small className="muted">Introdução da proposta</small>
              <p style={{ whiteSpace: "pre-wrap", margin: "4px 0 10px" }}>{d.introducao}</p>
            </>
          )}
          {d.observacoes && (
            <>
              <small className="muted">Observação</small>
              <p style={{ whiteSpace: "pre-wrap", margin: "4px 0 10px" }}>{d.observacoes}</p>
            </>
          )}
          {d.observacoes_internas && (
            <>
              <small className="muted">Observação interna</small>
              <p style={{ whiteSpace: "pre-wrap", margin: "4px 0 0" }} className="muted">
                {d.observacoes_internas}
              </p>
            </>
          )}
        </div>
      )}
    </>
  );
}
