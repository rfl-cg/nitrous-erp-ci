import { ApiError } from "@nitrous/api-client";
import { ArrowCounterClockwise, Briefcase, Cake, CaretRight, ChatCircleDots, ClipboardText, MapTrifold, NotePencil, Phone, Plus, ShoppingCart, Warning, Info } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { dataCurta as dataBR, fmtDiaISO as dataLonga } from "../../lib/datas";
import { OCULTO, oculto } from "../../ui/Protegido";
import { statusDe } from "../../lib/erro";
import { brl, contagem, iniciais } from "../../lib/format";
import { linkWeb } from "../../lib/links";
import { numeroAte, qtd } from "../../lib/numeros";
import { api, useCan } from "../../lib/session";
import { Sheet, Spinner } from "../../ui/ui";
import { FotoProduto } from "../../ui/FotoProduto";
import type { Cliente360 } from "./rota-local";
import { telefoneLink } from "./rota-local";
import { CadenciasDoCliente } from "./Cadencias";
import { useLevarAoPedido, type Compra, type NaoLevou } from "./repetir";
import "./crm-campo.css";
import "./repetir.css";

/**
 * O Cliente 360: lê do servidor e, sem sinal, cai no que a rota baixou de manhã (`clientes_360`). Quem não está na rota baixada
 * (visita avulsa) só abre com sinal.
 */
export function useCliente360(id: string | null | undefined, baixados: Cliente360[] | undefined) {
  const guardado = id ? baixados?.find((c) => c.cliente_id === id) : undefined;
  return useQuery({
    queryKey: ["crm", "cliente-360", id],
    enabled: !!id,
    retry: false,
    staleTime: 60_000,
    placeholderData: guardado,
    queryFn: async () => {
      try {
        return await api.call(api.client.GET("/crm-campo/clientes/{cliente_id}/360", { params: { path: { cliente_id: id! } } }));
      } catch (e) {
        if (guardado && (statusDe(e) ?? 500) >= 500) return guardado;
        throw e;
      }
    },
  });
}

export function AvisoDoCliente({ nivel, children }: { nivel: "info" | "warn" | "danger"; children: ReactNode }) {
  return (
    <div className={`crm-aviso ${nivel}`} role="status" data-testid={`crm-alerta-${nivel}`}>
      {nivel === "info" ? <Cake className="ic" /> : nivel === "danger" ? <Warning className="ic" /> : <Info className="ic" />}
      <span>{children}</span>
    </div>
  );
}

/** VU-18 e VU-21: o que a ficha deixa levar ao pedido; sem isto (ficha do computador) as listas são só de leitura. */
export type AcoesFicha = { ocupado: boolean; repetir: (compra: Compra) => void; por: (item: NaoLevou) => void; noPedido: (item_id: string) => number; itensNoPedido: number };

/** «Pôr N»: a quantidade arredondada como na sugestão (a rota baixada antes disto só tem a média). */
export const quantidadeDe = (i: NaoLevou) => Number(i.quantidade) || Math.round(Number(i.qtd_media)) || 1;

export function Cliente360Corpo({ c, acoes }: { c: Cliente360; acoes?: AcoesFicha }) {
  const vencido = Number(c.total_vencido) > 0;
  // o servidor não manda os títulos a quem não vê o crédito: total vazio não é «nenhum título»
  const semCredito = oculto(c.credito, "credito");
  return (
    <div className="crm-360" data-testid="crm-360">
      <div className="crm-hero">
        <span className="crm-ini" aria-hidden="true">{iniciais(c.nome)}</span>
        <div>
          <b>{c.nome}</b>
          <small>{[c.responsavel, c.frequencia ? `visita ${c.frequencia}` : ""].filter(Boolean).join(" · ") || "Sem responsável cadastrado"}</small>
        </div>
      </div>
      {c.alertas.map((a, n) => <AvisoDoCliente key={`${a.tipo}-${n}`} nivel={a.nivel}>{a.texto}</AvisoDoCliente>)}
      <div className="crm-acoes">
        {c.telefone && <a className="btn" href={telefoneLink(c.telefone)} data-testid="crm-ligar"><Phone className="ic" />Ligar</a>}
        {c.whatsapp_url && <a className="btn" href={linkWeb(c.whatsapp_url)} target="_blank" rel="noreferrer" data-testid="crm-whatsapp"><ChatCircleDots className="ic" />WhatsApp</a>}
      </div>
      <div className="crm-duo">
        <div className={`crm-mini ${vencido ? "ruim" : ""}`} data-testid="crm-vencidos">
          <small>Títulos vencidos</small>
          <b className="num">{semCredito ? OCULTO : brl(c.total_vencido)}</b>
          <span>{semCredito ? "" : c.titulos_vencidos.length ? `${c.titulos_vencidos.length} ${c.titulos_vencidos.length === 1 ? "título" : "títulos"} · o mais antigo há ${contagem(c.titulos_vencidos[0]!.dias_atraso, "dia", "dias")}` : "Nenhum título vencido"}</span>
        </div>
        <div className="crm-mini" data-testid="crm-credito">
          <small>Crédito disponível</small>
          <b className="num">{oculto(c.credito, "credito") ? OCULTO : c.credito.disponivel != null ? brl(c.credito.disponivel) : "Sem limite"}</b>
          <span>{oculto(c.credito, "credito") ? "" : c.credito.limite == null ? `Em aberto: ${brl(c.credito.em_uso)}` : c.credito.uso_pct == null ? `de ${brl(c.credito.limite)} · em uso: ${brl(c.credito.em_uso)}` : `de ${brl(c.credito.limite)} · utilizado: ${c.credito.uso_pct}%`}</span>
        </div>
      </div>
      {vencido && (
        <div className="crm-lista-v" data-testid="crm-cobrar">
          <b>Cobrar na visita</b>
          {c.titulos_vencidos.map((t) => <span key={`${t.descricao}-${t.vencimento}`}>{t.descricao} · {brl(t.valor)}, venceu {dataBR(t.vencimento)}</span>)}
        </div>
      )}
      <section className="crm-bloco" data-testid="crm-nao-levou">
        <h3>Compras recorrentes não incluídas <small>últimos 90 dias</small></h3>
        {c.nao_levou.length === 0 ? <p className="crm-vazio">Nenhum item fora do último pedido.</p> : (
          <ul className="crm-itens">
            {c.nao_levou.map((i) => {
              const tem = acoes?.noPedido(i.item_id) ?? 0;
              return (
                <li key={i.item_id}>
                  <FotoProduto id={i.foto_id} w={96} className="cp-foto-mini" />
                  <span className="crm-item-tx"><b>{i.nome}</b><small>Comprado em {i.vezes} pedidos · média {qtd(i.qtd_media)} {i.unidade}</small>{tem > 0 && <small className="crm-no-pedido">No pedido: {numeroAte(tem, 3)} {i.unidade}</small>}</span>
                  {acoes && <button type="button" className="btn crm-acao" disabled={acoes.ocupado} onClick={() => acoes.por(i)} aria-label={`Adicionar ${numeroAte(quantidadeDe(i), 3)} de ${i.nome}`} data-testid="crm-por"><Plus className="ic" />Adicionar {numeroAte(quantidadeDe(i), 3)}</button>}
                </li>
              );
            })}
          </ul>
        )}
        {acoes && acoes.itensNoPedido > 0 && <Link to="/campo/pedido" className="crm-ver-pedido" data-testid="crm-ver-pedido">Ver o pedido ({acoes.itensNoPedido} {acoes.itensNoPedido === 1 ? "item" : "itens"})<CaretRight className="ic" /></Link>}
      </section>
      <section className="crm-bloco" data-testid="crm-compras">
        <h3>Últimas compras</h3>
        {c.ultimas_compras.length === 0 ? <p className="crm-vazio">Nenhuma compra ainda.</p> : (
          <ul className="crm-itens">
            {c.ultimas_compras.map((p) => {
              const repete = !!acoes && !!p.linhas?.length;
              return (
                <li key={p.pedido_id}>
                  <span><b>Pedido {p.numero} · {dataBR(p.data)}</b><small>{p.itens} {p.itens === 1 ? "item" : "itens"}{repete ? ` · ${brl(p.total)}` : ""}{acoes && p.linhas_omitidas === "grande" ? " · grande demais para repetir pelo celular" : ""}{acoes && p.linhas_omitidas === "rota" && !p.linhas?.length ? " · os itens não vieram com a rota" : ""}</small></span>
                  {repete ? <button type="button" className="btn crm-acao" disabled={acoes.ocupado} onClick={() => acoes.repetir(p)} aria-label={`Repetir o pedido ${p.numero}`} data-testid="crm-repetir"><ArrowCounterClockwise className="ic" />Repetir</button> : <b className="num">{brl(p.total)}</b>}
                </li>
              );
            })}
          </ul>
        )}
        {c.dias_sem_compra != null && <p className="crm-vazio">{c.dias_sem_compra === 0 ? "Última compra hoje" : `Última compra há ${contagem(c.dias_sem_compra, "dia", "dias")}`}{c.ciclo_medio_dias ? ` · ciclo de compra: ${contagem(c.ciclo_medio_dias, "dia", "dias")}` : ""}.</p>}
      </section>
      <VisitaEOportunidades c={c} />
      <CadenciasDoCliente clienteId={c.cliente_id} nome={c.nome} />
      <ExecucaoENotas c={c} />
    </div>
  );
}

/** Última visita e oportunidades abertas: no Cliente 360 e na ficha do celular (CEL-04). */
export function VisitaEOportunidades({ c }: { c: Cliente360 }) {
  return (
    <>
      <section className="crm-bloco" data-testid="crm-ultima-visita">
        <h3>Última visita{c.ultima_visita ? ` · ${dataLonga(c.ultima_visita.data)} · ${c.ultima_visita.vendedor}` : ""}</h3>
        {c.ultima_visita ? (
          <>
            <div className="crm-pills">
              <span className={`crm-pill ${c.ultima_visita.resultado === "pedido" ? "ok" : ""}`}>{c.ultima_visita.resultado === "pedido" ? "Vendeu" : c.ultima_visita.resultado === "em_andamento" ? "Em andamento" : "Não vendeu"}</span>
              {c.ultima_visita.motivo && <span className="crm-pill w">{c.ultima_visita.motivo}</span>}
              {c.ultima_visita.duracao_min != null && <span className="crm-vazio">{c.ultima_visita.duracao_min} min</span>}
            </div>
            {c.ultima_visita.nota && <p className="crm-nota"><NotePencil className="ic" />{c.ultima_visita.nota}</p>}
          </>
        ) : <p className="crm-vazio">Nenhuma visita registrada.</p>}
      </section>
      <section className="crm-bloco" data-testid="crm-oportunidades">
        <h3><Briefcase className="ic" /> Oportunidades abertas</h3>
        {c.oportunidades.length === 0 ? <p className="crm-vazio">Nenhuma oportunidade aberta com este cliente.</p> : (
          <ul className="crm-itens">
            {c.oportunidades.map((o) => <li key={o.id}><span><b>{o.titulo}</b><small className={o.vencida ? "venc" : ""}>{o.etapa}{o.proxima_acao ? ` · ${o.proxima_acao}` : ""}{o.proxima_acao_em ? ` · ${dataBR(o.proxima_acao_em)}` : o.previsao ? ` · previsão ${dataBR(o.previsao)}` : ""}</small></span><b className="num">{brl(o.valor)}</b></li>)}
          </ul>
        )}
      </section>
    </>
  );
}

/** Última execução no ponto de venda e notas fixas. */
export function ExecucaoENotas({ c }: { c: Cliente360 }) {
  return (
    <>
      {c.ultima_execucao && (
        <section className="crm-bloco" data-testid="crm-ultima-execucao">
          <h3><ClipboardText className="ic" /> Última execução no ponto de venda <small>{c.ultima_execucao.data}</small></h3>
          <div className="crm-pills">
            <span className="crm-pill">{c.ultima_execucao.campanha}</span>
            {c.ultima_execucao.status === "rascunho" && <span className="crm-pill w">Rascunho</span>}
            {c.ultima_execucao.ausentes > 0 && <span className="crm-pill d">{c.ultima_execucao.ausentes} {c.ultima_execucao.ausentes === 1 ? "ausente" : "ausentes"}</span>}
            {c.ultima_execucao.pendentes > 0 && <span className="crm-pill w">{c.ultima_execucao.pendentes} sem resposta</span>}
            {c.ultima_execucao.fotos > 0 && <span className="crm-vazio">{c.ultima_execucao.fotos} {c.ultima_execucao.fotos === 1 ? "foto" : "fotos"}</span>}
          </div>
        </section>
      )}
      {c.notas_fixas && <section className="crm-bloco"><h3>Notas fixas</h3><p className="crm-nota">{c.notas_fixas}</p></section>}
    </>
  );
}

/** «Repetir» e «Adicionar» sobre o pedido do aparelho: no Cliente 360 da venda externa e na ficha do celular (CEL-04). */
export function useAcoesDoPedido(c: Cliente360): AcoesFicha {
  const { carrinho, ocupado, repetir, por } = useLevarAoPedido();
  const cliente = { id: c.cliente_id, nome: c.nome };
  const meu = carrinho.cliente?.id === c.cliente_id;
  return {
    ocupado,
    repetir: (compra) => void repetir(cliente, compra),
    por: (item) => void por(cliente, item),
    noPedido: (id) => (meu ? carrinho.linhas.filter((l) => l.item_id === id).reduce((t, l) => t + (Number(l.quantidade) || 0), 0) : 0),
    itensNoPedido: meu ? carrinho.itens : 0,
  };
}

/** A ficha no app do vendedor: a mesma, com «Repetir» e «Pôr N». Só aqui o carrinho é lido. */
function FichaComPedido({ c }: { c: Cliente360 }) {
  return <Cliente360Corpo c={c} acoes={useAcoesDoPedido(c)} />;
}

/** Cliente 360 em folha (celular e tablet) ou janela (computador). O rodapé leva ao check-in quando a tela passa a ação. */
export function Cliente360Sheet({ clienteId, nome, baixados, onFechar, onCheckin, onSugestao, onExecucao, onOportunidade }: { clienteId: string | null; nome?: string; baixados?: Cliente360[]; onFechar: () => void; onCheckin?: () => void; onSugestao?: () => void; onExecucao?: () => void; onOportunidade?: () => void }) {
  const q = useCliente360(clienteId, baixados);
  const can = useCan();
  // quem passa a sugestão é o app do vendedor (no CRM do computador a ficha é só de leitura)
  const Corpo = onSugestao && can("vendas.orcamentos.criar") ? FichaComPedido : Cliente360Corpo;
  return (
    <Sheet
      open={!!clienteId}
      onClose={onFechar}
      title={nome ? `Cliente · ${nome}` : "Cliente"}
      footer={onCheckin || onSugestao || onExecucao ? <><button type="button" className="btn" onClick={onFechar}>Voltar</button>{onOportunidade && <button type="button" className="btn" onClick={onOportunidade} data-testid="crm-360-oportunidade"><Briefcase className="ic" />Oportunidade</button>}{onExecucao && <button type="button" className="btn" onClick={onExecucao} data-testid="crm-360-execucao"><ClipboardText className="ic" />Execução no ponto de venda</button>}{onSugestao && <button type="button" className={`btn ${onCheckin ? "" : "primary"}`} onClick={onSugestao} data-testid="crm-360-sugestao"><ShoppingCart className="ic" />Sugerir pedido</button>}{onCheckin && <button type="button" className="btn primary" onClick={onCheckin} data-testid="crm-360-checkin"><MapTrifold className="ic" />Fazer check-in</button>}</> : undefined}
    >
      {q.isLoading && !q.data ? <div className="cp-centro"><Spinner /></div> : q.data ? <Corpo c={q.data} /> : (
        <p className="crm-vazio" role="alert" data-testid="crm-360-erro">Não foi possível abrir o cliente agora{q.error instanceof ApiError ? `: ${q.error.message}` : ". Sem conexão, apenas os clientes da rota baixada são abertos"}.</p>
      )}
    </Sheet>
  );
}
