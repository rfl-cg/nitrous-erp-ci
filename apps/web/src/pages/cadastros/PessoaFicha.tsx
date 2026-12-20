import { ApiError } from "@nitrous/api-client";
import { msgErroSimples } from "../../lib/erro";
import { ArrowLeft, ClockCounterClockwise, FileText, PencilSimple, Receipt, Trash } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { lazy, Suspense, useState } from "react";
import { RedeAviso } from "./RedeCredito";
import { capitalizar, fmtDiaISO } from "../../lib/datas";
import { brl, dataBR, dataHoraBR, iniciais, situacaoClass, situacaoLabel, compraSituacaoClass, compraSituacaoLabel, maskCPF } from "../../lib/format";
import { enderecoPrincipal, telefoneExibido } from "../../lib/pessoa";
import { OCULTO, oculto, ValorProtegido, type Classe } from "../../ui/Protegido";
import { numeroAte } from "../../lib/numeros";
import { useImagemProtegida } from "../../lib/imagem";
import { api, useCan } from "../../lib/session";
import { CodigoGerenteModal } from "../../ui/CodigoGerenteModal";
import { Anexos, useAnexos } from "../../ui/Anexos";
import { Empty, Spinner, Tabs, useConfirm, useToast } from "../../ui/ui";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { ErroCarregar, ErroOpcoes, NaoEncontrado, erroDoDetalhe } from "../../ui/ErroCarregar";
import { OQUE } from "../../lib/nomes-apoio";
import { AgendarRetorno } from "../agenda/AgendarRetorno";
import { BotaoInscreverCadencia } from "../campo/Cadencias";
import { Privacidade } from "./Privacidade";
import { ErroSaldoAdiantamento, useSaldoAdiantamento } from "../financeiro/AbaterAdiantamento";
import { LinhaTempoCliente } from "./LinhaTempoCliente";
import { PAPEIS, type TipoPessoaRota } from "./comum";
import { EnviarPortalCliente } from "./PortalClienteEnvio";
import { rotuloAcaoCliente } from "../../lib/auditoria-rotulos";
import "./mesclar.css";

// FOR-02: aba só leitura do fornecedor, em pedaço próprio (não pesa no carregamento da ficha)
const DesempenhoFornecedor = lazy(() => import("../estoque/DesempenhoFornecedor").then((m) => ({ default: m.DesempenhoFornecedor })));
const ExtratoPessoa = lazy(() => import("./ExtratoPessoa"));

const FidelidadeExtrato = lazy(() => import("../marketing/FidelidadeExtrato").then((m) => ({ default: m.FidelidadeExtrato })));

const SEGMENTO_CLASSE: Record<string, string> = { campeoes: "s-ok", fieis: "s-ok", promissores: "s-novo", em_risco: "s-vencer", hibernando: "s-wait", perdidos: "s-atraso" };

export function PessoaFicha({ rota, id }: { rota: TipoPessoaRota; id: string }) {
  const cfg = PAPEIS[rota];
  const can = useCan();
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const [extratoAberto, setExtratoAberto] = useState(false);
  const [aba, setAba] = useState<"transacoes" | "desempenho" | "eventos" | "anexos" | "detalhes" | "fidelidade" | "privacidade" | "linha">("transacoes");
  const p = useQuery({ queryKey: [rota, "item", id], queryFn: () => api.call(api.client.GET(`/${rota}/{id}` as "/clientes/{id}", { params: { path: { id } } })) });
  const eventos = useQuery({ queryKey: [rota, "eventos", id], enabled: aba === "eventos", queryFn: () => api.call(api.client.GET(`/${rota}/{id}/eventos` as "/clientes/{id}/eventos", { params: { path: { id } } })) });
  // erro-silencioso: só o selo «Em risco» no título; sem ele a ficha segue inteira e o relatório da carteira em risco tem o erro próprio
  const risco = useQuery({
    queryKey: ["carteira-risco", id], retry: false, staleTime: 60_000,
    enabled: rota === "clientes" && can("relatorios.vendas.ver") && can("vendas.vendas.ver"),
    queryFn: () => api.call(api.client.GET("/clientes/{id}/carteira-risco", { params: { path: { id } } })),
  });
  const adiantamento = useSaldoAdiantamento(id, rota === "fornecedores" && can("financeiro.pagar.ver")); // FIN-10: crédito do fornecedor, só leitura
  const anexos = useAnexos(cfg.papel, id);
  const fotoUrl = useImagemProtegida(p.data?.foto_id ? `/anexos/${p.data.foto_id}` : null).url;
  const [liberando, setLiberando] = useState(false);
  const [erroCodigo, setErroCodigo] = useState<string | undefined>();
  // erro-silencioso: só o selo do segmento RFM no título; sem ele a ficha segue inteira e o relatório «Clientes por RFM» continua no menu.
  const rfm = useQuery({
    queryKey: ["rfm-cliente", id], retry: false, staleTime: 60_000,
    enabled: rota === "clientes" && can("relatorios.vendas.ver") && can("vendas.vendas.ver"),
    queryFn: () => api.call(api.client.GET("/clientes/{id}/rfm", { params: { path: { id } } })),
  });

  if (p.isLoading) return <Spinner />;
  if (erroDoDetalhe(p)) return <ErroCarregar q={p} oque={`o cadastro d${cfg.artigo} ${cfg.nome}`} />;
  if (p.error || !p.data) return <NaoEncontrado titulo={`${capitalizar(cfg.nome)} não encontrad${cfg.artigo}`} text="Ele pode ter sido excluído." voltar={`/cadastros/${rota}`} />;
  const d = p.data;
  const end = enderecoPrincipal(d.enderecos);
  // PERM-17: valor mascarado ou oculto, com «Mostrar» para quem pode
  const ver = (campo: string, classe: Classe, valor?: string | null, formatar?: (v: string) => string) => (
    <ValorProtegido alvo={{ recurso: cfg.papel, id, campo }} classe={classe} valor={valor} restricoes={d} formatar={formatar} vazio="" />
  );

  // CAD-04: tira o cliente da espera ou do bloqueio; exige o código de gerente (o mesmo do desconto) e grava o histórico
  const liberarVenda = async (codigo: string) => {
    try {
      await api.call(api.client.PUT("/clientes/{id}/situacao-venda", { params: { path: { id } }, body: { situacao: "liberado", codigo_gerente: codigo } }));
      qc.invalidateQueries({ queryKey: [rota] });
      setLiberando(false);
      setErroCodigo(undefined);
      toast(`${p.data?.nome ?? "Cliente"} liberado para vender`);
    } catch (e) {
      if (e instanceof ApiError && e.fields.codigo_gerente) return setErroCodigo(e.fields.codigo_gerente);
      toast(msgErroSimples(e, "Não foi possível liberar."), "erro");
    }
  };
  const excluir = async () => {
    if (!(await confirm(`Excluir ${d.nome}?`, "O cadastro sai das listas e buscas. O histórico continua guardado.", "Excluir", true))) return;
    try {
      await api.call(api.client.DELETE(`/${rota}/{id}` as "/clientes/{id}", { params: { path: { id } } }));
      qc.invalidateQueries({ queryKey: [rota] });
      qc.invalidateQueries({ queryKey: ["total"] });
      toast(`${d.nome} excluído`);
      nav({ to: `/cadastros/${rota}` });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível excluir."), "erro");
    }
  };

  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            <Link to={`/cadastros/${rota}`} className="back">
              <ArrowLeft className="ic sm" /> {cfg.titulo}
            </Link>
          </div>
          <h1 style={{ display: "flex", alignItems: "center", gap: 10, flexWrap: "wrap" }}>
            {d.nome}
            {rota === "clientes" && d.situacao ? <span className={`status ${situacaoClass[d.situacao]}`}>{situacaoLabel[d.situacao]}</span> : null}
            {rota === "fornecedores" && d.compra_situacao && d.compra_situacao !== "liberado" ? (
              <span className={`status ${compraSituacaoClass[d.compra_situacao]}`} title={d.compra_motivo || undefined} data-testid="ficha-compra-situacao">
                {compraSituacaoLabel[d.compra_situacao]} para compras
              </span>
            ) : null}
            {rfm.data?.segmento && <Link to="/relatorios/$grupo/$id" params={{ grupo: "vendas", id: "clientes-rfm" }} className={`status ${SEGMENTO_CLASSE[rfm.data.segmento] ?? "s-draft"}`} style={{ whiteSpace: "normal", maxWidth: "100%" }} title={`RFM ${rfm.data.r}${rfm.data.f}${rfm.data.m}: ${rfm.data.compras} compras nos últimos 12 meses, ${rfm.data.dias} dias desde a última`} data-testid="selo-rfm">{rfm.data.segmento_nome}</Link>}
            {!d.ativo && <span className="status s-draft">Inativo</span>}
            {risco.data?.nivel && <Link to="/relatorios/$grupo/$id" params={{ grupo: "vendas", id: "carteira-em-risco" }} className={`status ${risco.data.nivel === "atencao" ? "s-vencer" : "s-atraso"}`} title={`${risco.data.dias} dias sem comprar; ciclo típico de ${numeroAte(Number(risco.data.ciclo_dias), 3)} dias`} data-testid="selo-em-risco">Em risco · {risco.data.dias} dias sem comprar</Link>}
            {rota === "clientes" && d.venda_situacao && d.venda_situacao !== "liberado" && (
              <span className={`status ${d.venda_situacao === "bloqueado" ? "s-cancel" : "s-wait"}`} data-testid="ficha-venda-situacao">
                {d.venda_situacao === "bloqueado" ? "Bloqueado para vender" : "Em espera"}
              </span>
            )}
          </h1>
          {rota === "clientes" && d.venda_situacao && d.venda_situacao !== "liberado" && (
            <div className="sub" data-testid="ficha-venda-motivo">
              {d.venda_motivo}
              {d.venda_libera_em ? ` · libera em ${fmtDiaISO(d.venda_libera_em)}` : ""}
            </div>
          )}
          <div className="sub">
            {capitalizar(cfg.nome)} #{d.codigo} · criad{cfg.artigo} em {dataBR(d.criado_em)}
            {d.criado_por ? ` por ${d.criado_por}` : ""} · atualizad{cfg.artigo} em {dataHoraBR(d.atualizado_em)}
          </div>
        </div>
        <div className="actions">
          {rota === "clientes" && <EnviarPortalCliente clienteId={id} nome={d.nome} />}
          {rota === "clientes" && <AgendarRetorno cliente={{ id, nome: d.nome }} origemTipo="pessoa" origemId={id} />}
          {rota === "clientes" && <BotaoInscreverCadencia clienteId={id} nome={d.nome} />}
          {rota === "clientes" && d.venda_situacao && d.venda_situacao !== "liberado" && can(`${cfg.perm}.editar`) && (
            <button className="btn" onClick={() => setLiberando(true)} data-testid="liberar-venda">
              Liberar para vender
            </button>
          )}
          {(rota === "clientes" ? can("financeiro.receber.ver") : rota === "fornecedores" && can("financeiro.pagar.ver")) && (
            <button className="btn" onClick={() => setExtratoAberto(true)} data-testid="extrato-abrir">
              <FileText className="ic" />
              Extrato
            </button>
          )}
          {can(`${cfg.perm}.excluir`) && (
            <button className="btn ghost" onClick={excluir}>
              <Trash className="ic" />
              Excluir
            </button>
          )}
          {can(`${cfg.perm}.editar`) && (
            <Link to={`/cadastros/${rota}/${id}/editar`} className="btn primary" data-testid="editar">
              <PencilSimple className="ic" />
              Editar
            </Link>
          )}
        </div>
      </div>

      {d.mesclado_em && (
        <div className="mescla-ficha reveal" role="status" data-testid="mesclado-em">
          <span>
            Mesclad{cfg.artigo} em {dataHoraBR(d.mesclado_em.em)} no cadastro
          </span>
          <Link to={`/cadastros/${rota}/${d.mesclado_em.destino_id}`} className="link">
            {d.mesclado_em.destino_nome} #{d.mesclado_em.destino_codigo}
          </Link>
          <span className="muted">{d.mesclado_em.por ? `por ${d.mesclado_em.por}` : ""}</span>
        </div>
      )}

      {extratoAberto && (rota === "clientes" || rota === "fornecedores") && (
        <Suspense fallback={null}>
          <ExtratoPessoa id={id} nome={d.nome} papel={rota === "clientes" ? "cliente" : "fornecedor"} aberto onFechar={() => setExtratoAberto(false)} />
        </Suspense>
      )}
      <div className="ficha">
        <aside className="ficha-card reveal">
          <div className="who">
            {fotoUrl ? <img className="big-avatar" src={fotoUrl} alt="" /> : <div className="big-avatar">{iniciais(d.nome)}</div>}
            <div>
              <b>{d.razao_social || d.nome}</b>
              <span className="mono">{d.documento_formatado || oculto(d, "pessoal") ? ver("documento", "pessoal", d.documento_formatado, (v) => (/^\d{11}$/.test(v) ? maskCPF(v) : v)) : "Sem documento"}</span>
            </div>
          </div>
          {rota === "clientes" && (
            <div className="kpis">
              <div>
                <span>Comprado em 12 meses</span>
                <b className="num" data-testid="comprado-12">{brl(d.comprado_12_meses)}</b>
              </div>
              <div>
                <span>Em aberto</span>
                <b className="num" data-testid="em-aberto">{brl(d.em_aberto)}</b>
              </div>
              <div>
                <span>Limite de crédito</span>
                <b className="num">{oculto(d, "credito") ? OCULTO : d.limite_credito ? brl(d.limite_credito) : "Sem limite"}</b>
                {d.limite_credito && (
                  <>
                    <div className="bar" data-testid="barra-limite">
                      <i style={{ width: `${Math.min(100, (Number(d.limite_em_uso) / Number(d.limite_credito)) * 100)}%`, ...(Number(d.limite_em_uso) > Number(d.limite_credito) ? { background: "var(--danger)" } : {}) }} />
                    </div>
                    <small className="muted">
                      Em uso {brl(d.limite_em_uso)} de {brl(d.limite_credito)}
                    </small>
                  </>
                )}
                <RedeAviso rede={d.rede} />
              </div>
            </div>
          )}
          {rota === "fornecedores" && <ErroSaldoAdiantamento q={adiantamento} />}
          {rota === "fornecedores" && adiantamento.data && Number(adiantamento.data.saldo) > 0 && (
            <div className="kpis">
              <div>
                <span>Adiantamento disponível</span>
                <b className="num" data-testid="adiantamento-disponivel">{brl(adiantamento.data.saldo)}</b>
                <small className="muted">Abate as próximas contas a pagar</small>
              </div>
            </div>
          )}
          <dl className="kv">
            <dt>Tipo</dt>
            <dd>{{ PF: "Pessoa física", PJ: "Pessoa jurídica", EX: "Estrangeiro" }[d.tipo_pessoa]}</dd>
            {d.tipo_pessoa === "PJ" && (
              <>
                <dt>Insc. estadual</dt>
                <dd className="mono">{d.ie_isento ? "Isento" : d.ie || "—"}</dd>
                {rota !== "transportadoras" && (
                  <>
                    <dt>Contribuinte</dt>
                    <dd>{({ 1: "Contribuinte ICMS", 2: "Contribuinte isento", 9: "Não contribuinte" } as Record<number, string>)[d.tipo_contribuinte ?? 0] ?? "—"}</dd>
                  </>
                )}
              </>
            )}
            <dt>Telefone</dt>
            <dd>{telefoneExibido(d) || oculto(d, "contato") ? ver(d.telefone ? "telefone" : "celular", "contato", telefoneExibido(d)) : "—"}</dd>
            <dt>E-mail</dt>
            <dd className="ell">{d.email || oculto(d, "contato") ? ver("email", "contato", d.email) : "—"}</dd>
            {rota !== "transportadoras" && (
              <>
                <dt>Vendedor</dt>
                <dd>{d.vendedor_nome || "—"}</dd>
              </>
            )}
            <dt>Endereço</dt>
            <dd>
              {end ? (
                <>
                  {oculto(d, "contato") ? <span className="muted">{OCULTO}</span> : end.logradouro}
                  {end.numero ? `, ${end.numero}` : ""}
                  {end.bairro ? ` · ${end.bairro}` : ""}
                  <br />
                  {end.cidade}
                  {end.uf ? ` / ${end.uf}` : ""}
                </>
              ) : (
                "—"
              )}
            </dd>
          </dl>
        </aside>

        <div className="ficha-main reveal">
          <Tabs
            value={aba}
            onChange={setAba}
            items={[
              { value: "transacoes", label: rota === "transportadoras" ? "Operações" : "Transações" },
              ...(rota === "fornecedores" && can("estoque.compras.ver") ? [{ value: "desempenho" as const, label: "Desempenho" }] : []),
              { value: "eventos", label: "Eventos" },
              { value: "anexos", label: "Anexos", count: anexos.data?.length },
              { value: "detalhes", label: "Detalhes" },
              ...(rota === "clientes" && can("marketing.fidelidade.ver") ? [{ value: "fidelidade" as const, label: "Fidelidade" }] : []),
              ...(can("cadastros.privacidade") ? [{ value: "privacidade" as const, label: "Privacidade" }] : []),
              ...(rota === "clientes" && can("cadastros.clientes.ver") ? [{ value: "linha" as const, label: "Linha do tempo" }] : []),
            ]}
          />
          {aba === "transacoes" && (
            <Empty
              icon={<Receipt className="ic" style={{ width: 26, height: 26 }} />}
              title={rota === "transportadoras" ? "Nenhuma operação transportada ainda" : "Nenhuma transação ainda"}
              text={rota === "clientes" ? "Vendas, recebimentos e orçamentos deste cliente aparecem aqui quando os módulos de Vendas e Financeiro estiverem ativos." : "As compras e operações ligadas a este cadastro aparecem aqui nas próximas etapas."}
            />
          )}
          {aba === "desempenho" && (
            <Suspense fallback={<Spinner />}>
              <DesempenhoFornecedor id={id} />
            </Suspense>
          )}
          {aba === "linha" && rota === "clientes" && <LinhaTempoCliente id={id} />}
          {aba === "eventos" &&
            (
              <CorpoDaLista
                q={eventos}
                oque="os eventos"
              >
                <ul className="timeline big">
                {(eventos.data ?? []).map((e) => (
                  <li key={e.id} className="done">
                    <span />
                    <div title={rotuloAcaoCliente(e.acao).codigo}>
                      {rotuloAcaoCliente(e.acao).texto}
                      {e.acao === "atualizado" && !!e.dados && (
                        <small className="mudancas">{Object.keys((e.dados as { campos?: Record<string, unknown> }).campos ?? {}).join(", ") || "sem mudanças"}</small>
                      )}
                      <small>
                        <ClockCounterClockwise className="ic sm" /> {dataHoraBR(e.criado_em)} · {e.ator_nome || "Sistema"}
                        {e.canal === "mcp" ? " · via agente de IA (MCP)" : ""}
                      </small>
                    </div>
                  </li>
                ))}
              </ul>
              </CorpoDaLista>
            )}
          {aba === "fidelidade" && (
            <Suspense fallback={<Spinner />}>
              <FidelidadeExtrato clienteId={id} />
            </Suspense>
          )}
          {aba === "anexos" && <ErroOpcoes q={anexos} oque={OQUE.anexos} />}
          {aba === "anexos" && <Anexos entidade={cfg.papel} id={id} podeEditar={can(`${cfg.perm}.editar`)} podeEnviar />}
          {aba === "privacidade" && <Privacidade rota={rota} id={id} codigo={d.codigo} anonimizadoEm={d.anonimizado_em ?? undefined} completaEm={d.anonimizacao_completa_em ?? undefined} />}
          {aba === "detalhes" && (
            <div className="detalhes">
              <section>
                <h3>Endereços</h3>
                {(d.enderecos ?? []).length === 0 && <p className="muted small">Nenhum endereço.</p>}
                {(d.enderecos ?? []).map((e, i) => (
                  <p key={i}>
                    <b>{e.tipo_nome || "Endereço"}</b>
                    {e.principal && <span className="badge-soon">principal</span>}
                    <br />
                    {oculto(d, "contato") ? <span className="muted">{OCULTO}</span> : ver(`enderecos.${i}.logradouro`, "contato", e.logradouro)}
                    {e.numero ? <>, {ver(`enderecos.${i}.numero`, "contato", e.numero)}</> : ""} {ver(`enderecos.${i}.complemento`, "contato", e.complemento)} · {e.bairro} · {e.cidade}/{e.uf} · CEP {ver(`enderecos.${i}.cep`, "contato", e.cep)}
                  </p>
                ))}
              </section>
              <section>
                <h3>Contatos</h3>
                {(d.contatos ?? []).length === 0 && <p className="muted small">Nenhum contato extra.</p>}
                {(d.contatos ?? []).map((c, i) => (
                  <p key={i}>
                    <b>{c.tipo_nome || "Contato"}</b> {c.nome && `· ${c.nome}`} — {ver(`contatos.${i}.valor`, "contato", c.valor)}
                  </p>
                ))}
              </section>
              {d.observacoes && (
                <section>
                  <h3>Observações</h3>
                  <p style={{ whiteSpace: "pre-wrap" }}>{d.observacoes}</p>
                </section>
              )}
            </div>
          )}
        </div>
      </div>
      <CodigoGerenteModal
        aberto={liberando}
        titulo="Liberar para vender"
        texto="O cliente volta a vender normalmente. Só o gerente libera: informe o código de gerente. A mudança fica no histórico."
        acao="Liberar"
        erro={erroCodigo}
        aoFechar={() => (setLiberando(false), setErroCodigo(undefined))}
        aoConfirmar={liberarVenda}
      />
      {node}
    </>
  );
}
