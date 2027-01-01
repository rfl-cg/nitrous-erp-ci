import { CaretRight, ClipboardText, ClockCountdown, FunnelSimple, MagnifyingGlass, PaperPlaneTilt, ShareNetwork, Warning, X } from "@phosphor-icons/react";
import { FolhaAssinado } from "./Fecho";
import type { Schemas } from "@nitrous/api-client";
import { Link } from "@tanstack/react-router";
import { lazy, type ReactNode } from "react";
import { brl, horaBR } from "../../lib/format";
import { rotuloDia } from "../../lib/datas";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { Empty, Spinner, Tabs } from "../../ui/ui";
import { dataBRd } from "../vendas/comum";
import { assinaturaAlterada, assinaturaValida, hashDocumento } from "./assinatura";
import { AssinaturaSheet } from "./AssinaturaSheet";
import { type RascunhoCampo } from "./carrinho";
import { pagamentoCurto } from "./passos";
import { rotuloEstado, textoDias, totalDe, validade, FILTROS_RASCUNHO, porDia } from "./guardados";
import { virgula } from "../../lib/numeros";
import { usarPrecosNovos } from "./fila-campo";
import "./rascunhos.css";
import { ComMicrofone } from "../../ui/Microfone";
import { AssinaturasARefazer, EnviosAConferir, FolhaRascunho, nItens, useNoSistema, usePedidosDoVendedor, type Aba } from "./rascunhos-hooks";

// CEL-06b: no celular a mesma lista tem outra apresentação, baixada só lá.
const RascunhosCelular = lazy(() => import("./celular/RascunhosCelular"));

/** Pedidos do vendedor (VC-06): «Rascunhos» (guardados no aparelho, com validade) × «No sistema» (os orçamentos que ele já enviou). */
export function CampoRascunhos() {
  return <VistaPorModo celular={<RascunhosCelular />} mesa={<RascunhosDeMesa />} />;
}

function RascunhosDeMesa() {
  const p = usePedidosDoVendedor();
  const {
    c, carregado, rascunhos, enviados, online, node, aba, setAba, setAberto, enviando, busca, setBusca, filtro, setFiltro, vendoFiltros, setVendoFiltros,
    marcados, setMarcados, funcionarioId, fila, noSistema, buscandoSistema, erroSistema, resumo, enviar, enviarVarios, visiveis, selecao, marcar, colocarNaFila, enviarAssinado, enviandoAssinado, fecharAssinado, continuar, descartar, sheet, doAssinado, oCartao, emAndamento, toast, escopo,
  } = p;

  return (
    <div className={`cp-pg cp-rasc ${!online && fila.total > 0 ? "sem-sinal" : ""}`} data-testid="campo-rascunhos">
      <div className="cp-rasc-topo">
        <Tabs<Aba>
          value={aba}
          onChange={(a) => {
            setAba(a);
            setMarcados(null);
          }}
          items={[
            { value: "rascunhos", label: "Rascunhos", count: rascunhos.length },
            { value: "sistema", label: "No sistema", count: funcionarioId ? noSistema.data && noSistema.data.items.length + enviados.filter((r) => r.documento === "venda" && !noSistema.data.items.some((p) => p.id === r.pedido_id)).length : enviados.length },
          ]}
        />
        {aba === "rascunhos" && (marcados || resumo.prontos.length > 0) && (
          <button type="button" className="btn ghost" onClick={() => setMarcados(marcados ? null : new Set())} data-testid="campo-selecionar">
            {marcados ? "Cancelar" : "Selecionar"}
          </button>
        )}
      </div>

      {aba === "rascunhos" && oCartao}

      {aba === "rascunhos" && (
        <>
          {emAndamento && (
            <Link to="/campo/pedido" className="cp-card" data-testid="campo-em-andamento">
              <b>Pedido em andamento</b>
              <span>{c.cliente ? `${c.cliente.nome} · ` : ""}{nItens(c.itens)} · {virgula(String(c.unidades))} un · <span className="num">{brl(c.totalFinal)}</span></span>
            </Link>
          )}

          {rascunhos.length > 0 && (
            <div className="cp-rasc-busca">
              <label className="cp-busca">
                <MagnifyingGlass className="ic" />
                <ComMicrofone aoTexto={setBusca}>
                  <input type="search" inputMode="search" placeholder="Buscar cliente" aria-label="Buscar cliente" value={busca} onChange={(e) => setBusca(e.target.value)} />
                </ComMicrofone>
                {busca && (
                  <button type="button" className="cp-busca-x" aria-label="Limpar busca" onClick={() => setBusca("")}><X className="ic" /></button>
                )}
              </label>
              <button type="button" className={`cp-chip cp-rasc-filtrar ${filtro !== "todos" ? "on" : ""}`} aria-label="Filtros" aria-expanded={vendoFiltros} onClick={() => setVendoFiltros((v) => !v)} data-testid="campo-rascunho-filtros">
                <FunnelSimple className="ic" />
              </button>
            </div>
          )}
          {rascunhos.length > 0 && (vendoFiltros || filtro !== "todos") && (
            <div className="cp-chips" role="group" aria-label="Filtros dos rascunhos">
              {FILTROS_RASCUNHO.map(([v, nome]) => (
                <button key={v} type="button" className={`cp-chip ${filtro === v ? "on" : ""}`} aria-pressed={filtro === v} onClick={() => setFiltro(v)}>{nome}</button>
              ))}
            </div>
          )}

          {resumo.assinadosPendentes > 0 && (
            <p className="cp-rasc-alerta erro" data-testid="campo-aviso-assinados"><Warning className="ic" />{resumo.assinadosPendentes === 1 ? "1 assinado e ainda não enviado" : `${resumo.assinadosPendentes} assinados e ainda não enviados`}</p>
          )}
          {resumo.somem && (
            <p className="cp-rasc-alerta" data-testid="campo-aviso-validade"><Warning className="ic" />{resumo.somem.n === 1 ? "1 expira" : `${resumo.somem.n} expiram`} em até {textoDias(resumo.somem.dias)}</p>
          )}

          {marcados && (
            <div className="cp-rasc-lote cp-rasc-sel" data-testid="campo-selecao">
              <span><b>{selecao.length} {selecao.length === 1 ? "selecionado" : "selecionados"}</b> · <span className="num">{brl(selecao.reduce((t, r) => t + totalDe(r), 0))}</span></span>
              <button
                type="button"
                className="btn primary"
                disabled={!selecao.length || enviando}
                onClick={async () => {
                  if (online) await enviarVarios(selecao);
                  else if (!(await colocarNaFila(selecao))) return;
                  setMarcados(null);
                }}
                data-testid="campo-enviar-selecionados"
              >
                {online ? <PaperPlaneTilt className="ic" /> : <ClockCountdown className="ic" />}
                {online ? "Enviar" : "Colocar na fila"} {selecao.length > 0 && selecao.length} {selecao.length === 1 ? "selecionado" : "selecionados"}
              </button>
            </div>
          )}

          {!marcados && resumo.prontos.length > 0 && (
            <div className="cp-rasc-lote" data-testid="campo-resumo-prontos">
              <span><b>{resumo.prontos.length} {resumo.prontos.length === 1 ? "pronto" : "prontos"}</b> · <span className="num">{brl(resumo.totalProntos)}</span></span>
              <button type="button" className="btn primary" disabled={!online || enviando} onClick={() => void enviarVarios(resumo.prontos)} data-testid="campo-enviar-prontos">
                <PaperPlaneTilt className="ic" />Enviar {resumo.prontos.length} {resumo.prontos.length === 1 ? "pronto" : "prontos"}
              </button>
              {!online && (
                <button type="button" className="btn primary" onClick={() => void colocarNaFila(resumo.prontos)} data-testid="campo-fila-prontos">
                  <ClockCountdown className="ic" />Colocar {resumo.prontos.length} na fila
                </button>
              )}
            </div>
          )}

          {!carregado ? (
            <div className="cp-centro"><Spinner /></div>
          ) : rascunhos.length === 0 ? (
            <Empty icon={<ClipboardText className="ic" />} title="Nenhum rascunho" text="Monte um pedido e toque em «Salvar rascunho» na revisão: ele fica salvo neste aparelho até o envio." action={<Link className="btn primary" to="/campo">Abrir o catálogo</Link>} />
          ) : visiveis.length === 0 ? (
            <p className="cp-nota" data-testid="campo-rascunho-sem-resultado">Nenhum rascunho com essa busca ou filtro.</p>
          ) : (
            porDia(visiveis).map((g) => (
              <section key={g.dia} aria-label={rotuloDia(g.dia)}>
                <h3 className="cp-rasc-dia">{rotuloDia(g.dia)}</h3>
                <ul className="cp-rasc-lista" aria-label={`Rascunhos: ${rotuloDia(g.dia)}`}>
                  {g.itens.map((r) => {
                    const e = rotuloEstado(r);
                    const v = validade(r);
                    const nome = r.cliente?.nome ?? "cliente não selecionado";
                    return (
                      <li key={r.id} className="cp-rasc-it" data-testid="campo-rascunho" data-estado={r.estado}>
                        {marcados && (
                          <label className="cp-rasc-marca">
                            <input type="checkbox" aria-label={`Selecionar rascunho de ${nome}`} checked={marcados.has(r.id) && r.estado === "pronto"} disabled={r.estado !== "pronto"} onChange={() => marcar(r.id)} />
                          </label>
                        )}
                        <button type="button" className="cp-rasc-corpo" onClick={() => (marcados ? r.estado === "pronto" && marcar(r.id) : setAberto(r.id))} aria-label={`${marcados ? "Marcar" : "Abrir"} rascunho de ${nome}`}>
                          <span className="cp-rasc-t">
                            <b>{r.cliente?.nome ?? "Sem cliente"}</b>
                            <span className={`cp-rasc-selo ${e.tom}`} data-testid="campo-rascunho-estado">{e.texto}</span>
                          </span>
                          <small>{nItens(r.linhas.length)} · <span className="num">{brl(totalDe(r))}</span></small>
                          <small data-testid="campo-rascunho-pagamento">{pagamentoCurto(r.pagamento)} · <span className="num">{horaBR(r.mexido_em)}</span></small>
                          {assinaturaValida(r) && <small className="ok" data-testid="campo-rascunho-assinado">Assinado{r.assinatura?.lat != null ? " · localização registrada" : ""}</small>}
                          {assinaturaAlterada(r) && <small className="aviso" data-testid="campo-rascunho-alterado">Documento alterado: assinar novamente</small>}
                          {r.estado === "precisa_revisao" && r.erros?.length ? <small className="erro">{r.erros.length === 1 ? r.erros[0] : `${r.erros.length} pontos para conferir`}</small> : null}
                          {v.aviso && !v.vencido && <small className="aviso">Expira em até {textoDias(v.dias ?? 0)}</small>}
                        </button>
                        {marcados ? null : r.estado === "pronto" ? (
                          <button type="button" className="btn primary cp-rasc-env" disabled={!online} onClick={() => void enviar(r)} data-testid="campo-rascunho-enviar">
                            {online ? "Enviar" : "Aguardando conexão"}
                          </button>
                        ) : r.estado === "na_fila" ? (
                          <ClockCountdown className="ic cp-rasc-seta" aria-hidden />
                        ) : (
                          <CaretRight className="ic cp-rasc-seta" aria-hidden />
                        )}
                      </li>
                    );
                  })}
                </ul>
              </section>
            ))
          )}
        </>
      )}

      {aba === "sistema" && <NoSistema carregando={buscandoSistema} erro={erroSistema} itens={funcionarioId && !erroSistema ? noSistema.data?.items : undefined} locais={enviados} topo={oCartao} />}

      <FolhaRascunho
        r={sheet}
        online={online}
        onFila={async (r) => {
          if (await colocarNaFila([r])) setAberto(null);
        }}
        onPrecosNovos={async (r) => {
          if (!escopo) return;
          await usarPrecosNovos(escopo, r);
          toast("Preços atualizados no pedido");
        }}
        onFechar={() => setAberto(null)}
        onEnviar={async (r) => {
          const res = await enviar(r);
          if (res.tipo === "ok") setAberto(null);
        }}
        onContinuar={continuar}
        onDescartar={descartar}
      />
      <FolhaAssinado r={doAssinado} online={online} enviando={enviandoAssinado} onEnviar={enviarAssinado} onFechar={fecharAssinado} />
      {node}
    </div>
  );
}

function NoSistema({ carregando, erro, itens, locais, topo }: { carregando: boolean; erro: boolean; itens?: Schemas["PedidoResumo"][]; locais: RascunhoCampo[]; topo: ReactNode }) {
  const { lista, conflitos, aConferir, mandarCopia, refazer, setRefazer, abrirRefazer, gravarDeNovo } = useNoSistema(itens, locais);
  if (carregando) return <>{topo}<div className="cp-centro"><Spinner /></div></>;
  if (!lista.length && !conflitos.length && !aConferir.length) return topo ?? <Empty icon={<ClipboardText className="ic" />} title="Nenhum pedido no sistema" text={erro ? "Não foi possível consultar o sistema agora." : "Os orçamentos que você enviar aparecem aqui."} />;
  return (
    <>
      <EnviosAConferir aConferir={aConferir} />
      <AssinaturasARefazer conflitos={conflitos} onRefazer={(r) => void abrirRefazer(r)} />
      {topo}
      <ul className="cp-rasc-lista" aria-label="Pedidos no sistema">
        {lista.map((p) => (
          <li key={p.id} className="cp-rasc-it" data-testid="campo-no-sistema">
            <div className="cp-rasc-corpo estatico">
              <span className="cp-rasc-t">
                <b>{p.documento === "venda" ? "Venda" : "Orçamento"} nº {p.numero}</b>
                {p.situacao && <span className={`cp-rasc-selo ${p.aviso ? "aviso" : "neutro"}`}>{p.situacao}</span>}
              </span>
              <small>{p.cliente}</small>
              <small><span className="num">{brl(p.total)}</span> · {dataBRd(p.data)}</small>
              {p.aviso && <small className="aviso">{p.aviso}</small>}
            </div>
            {/* esperando aprovação ou sem ela não vai ao cliente, como no cartão «Pedido enviado» */}
            {!p.semCopia && (
              <button type="button" className="btn cp-rasc-env" aria-label={`Enviar cópia ${p.documento === "venda" ? "da venda" : "do orçamento"} ${p.numero} ao cliente`} onClick={() => mandarCopia(p.id, locais.find((r) => r.pedido_id === p.id)?.cliente?.telefone, p.documento)} data-testid="campo-copia-cliente">
                <ShareNetwork className="ic" />Cópia
              </button>
            )}
          </li>
        ))}
      </ul>
      <AssinaturaSheet aberto={!!refazer} onFechar={() => setRefazer(null)} cliente={refazer?.cliente ?? ""} total={refazer?.total ?? 0} hash={refazer ? hashDocumento(refazer.r) : ""} fotoAnterior={refazer && refazer.clienteId === refazer.r.cliente?.id ? refazer.r.assinatura?.foto : undefined} onConfirmar={gravarDeNovo} />
    </>
  );
}

