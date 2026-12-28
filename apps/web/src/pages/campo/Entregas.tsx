import { ArrowRight, Barcode, Camera, CaretRight, Check, ClockCountdown, Minus, NavigationArrow, Phone, Plus, ClipboardText, Truck, Warning, X, MapPin } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { Link, useNavigate, useParams } from "@tanstack/react-router";
import { lazy, Suspense, useEffect, useRef, useState } from "react";
import { imprimirDocumento } from "../../lib/documentos";
import { cabecalhoIdempotencia, useIntencao } from "../../lib/idempotencia";
import { avisoPopupBloqueado, brl, contagem, horaBR, plural } from "../../lib/format";
import { escopoDe, type Escopo } from "../../lib/offline/armazem";
import { aoMudarCargas, cargaAberta, cargasLocais, entregasEmRevisao, guardarCarga, paradaAberta, proximoSeparado, registrar, resumoSeparacao, sincronizarEntregas, textoBipe, type Acao, type Carga, type Parada } from "../../lib/offline/entregas";
import { MOTIVOS_NAO_ENTREGUE } from "../../lib/offline/entregas-regras";
import { reduzirFoto } from "../../lib/reduzir-foto";
import { filaCampo, type ItemFila } from "../../lib/offline/fila";
import { aoMudarFila } from "../../lib/offline/fila";
import { useAvisarFalha } from "../../ui/useAvisarFalha";
import { useRede } from "../../lib/offline/rede";
import { api, useCan, useMe } from "../../lib/session";
import { CamposProva, ConfirmarProva, useProvaEntrega } from "../../ui/ProvaEntrega";
import { Empty, Motivo, Sheet, Spinner, useConfirm, useToast } from "../../ui/ui";
import { comUnidade, juntar, LinhaProduto } from "../../ui/LinhaProduto";
import { radiosTeclado, useAbasTeclado } from "../../ui/useAbasTeclado";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { chegadaTexto, duracao, ErroMapaEntregas, useMapaEntregas } from "../vendas/rotaEntrega";
import { acharLinha, lerPonto, nomeLinha } from "./entregas-apoio";
import { LeitorCodigo } from "./LeitorCodigo";
import "./rascunhos.css"; // lista de cartões (cp-rasc-*) reaproveitada pela lista de cargas
import "./entregas.css";
import { arred, numeroAte, qtd as qtdTexto } from "../../lib/numeros";
import { ativosOuAtual, useFuncionarios } from "../../lib/listas-apoio";

const RotaCargaMapa = lazy(() => import("../vendas/RotaCargaMapa"));

const STATUS_CARGA: Record<string, string> = { separando: "Separando", pronta: "Carga pronta", em_rota: "Em rota", concluida: "Concluída", cancelada: "Cancelada" };
const STATUS_PARADA: Record<string, string> = { pendente: "A entregar", chegou: "No local", entregue: "Entregue", nao_entregue: "Não entregue", adiada: "Adiada" };
const hora = (iso?: string | null) => horaBR(iso, { vazio: "" });
const nItens = (n: number) => contagem(n, "linha", "linhas");

/** As cargas do aparelho (cópia local) e a atualização com o servidor quando há sinal. */
function useCargas(e: Escopo | undefined) {
  const [cargas, setCargas] = useState<Carga[] | null>(null);
  const rede = useRede();
  const chave = e ? `${e.user_id}:${e.loja_id}` : "";
  useEffect(() => {
    if (!e) return;
    let vivo = true;
    const ler = () => void cargasLocais(e).then((l) => vivo && setCargas(l));
    ler();
    const solta = aoMudarCargas(ler);
    return () => {
      vivo = false;
      solta();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- chave resume o escopo; o objeto e muda a cada render
  }, [chave]);
  useEffect(() => {
    // melhor-esforço: se não atualizou, a tela segue com as cargas guardadas no aparelho; tenta de novo quando o sinal voltar ou ao reabrir
    if (e && rede.online) void sincronizarEntregas(e).catch(() => undefined);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- chave resume o escopo; o objeto e muda a cada render
  }, [chave, rede.online]);
  return cargas;
}

function useRevisao(e: Escopo | undefined) {
  const [itens, setItens] = useState<ItemFila[]>([]);
  const chave = e ? `${e.user_id}:${e.loja_id}` : "";
  useEffect(() => {
    if (!e) return;
    let vivo = true;
    const ler = () => void entregasEmRevisao(e).then((l) => vivo && setItens(l));
    ler();
    const solta = aoMudarFila(ler);
    return () => {
      vivo = false;
      solta();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- chave resume o escopo; o objeto e muda a cada render
  }, [chave]);
  return itens;
}

function Revisao({ e }: { e: Escopo }) {
  const itens = useRevisao(e);
  if (!itens.length) return null;
  return (
    <section className="ent-rev" aria-label="Envios que o sistema recusou" data-testid="entregas-revisao">
      {itens.map((i) => (
        <div key={i.id} className="cp-rasc-alerta erro">
          <Warning className="ic" />
          <span style={{ flex: 1 }}>{i.erro ?? "O sistema recusou este envio."}</span>
          <button type="button" className="btn sm" onClick={() => void filaCampo(e).reenviar(i.id)}>Tentar novamente</button>
          <button type="button" className="btn sm" onClick={() => void filaCampo(e).descartar(i.id)}>Descartar</button>
        </div>
      ))}
    </section>
  );
}

// ---------- Lista de cargas ----------

/** As duas rotas (`/campo/entregas` e `/campo/entregas/$id`) usam esta entrada: um só componente carregado sob demanda. */
const SEM_SINAL = "Sem conexão: a montagem da carga exige o sistema";

export function CampoEntregas() {
  const { id } = useParams({ strict: false }) as { id?: string };
  return id ? <CampoCarga /> : <ListaCargas />;
}

function ListaCargas() {
  const { data: me } = useMe();
  const can = useCan();
  const e = me ? escopoDe(me) : undefined;
  const cargas = useCargas(e);
  const rede = useRede();
  const [nova, setNova] = useState(false);
  const nav = useNavigate();
  if (!e || !cargas) return <div className="cp-centro"><Spinner /></div>;
  const abertas = cargas.filter(cargaAberta);
  return (
    <div className="cp-pg ent" data-testid="campo-entregas">
      <Revisao e={e} />
      {can("vendas.entregas.criar") && (
        <>
          <button type="button" className="btn primary ent-nova" onClick={() => setNova(true)} disabled={!rede.online} title={rede.online ? undefined : SEM_SINAL} aria-describedby={rede.online ? undefined : "entregas-nova-motivo"} data-testid="entregas-nova">
            <Plus className="ic" />Nova carga
          </button>
          {!rede.online && <Motivo id="entregas-nova-motivo">{SEM_SINAL}</Motivo>}
        </>
      )}
      {abertas.length === 0 ? (
        <Empty icon={<Truck />} title="Nenhuma carga para entregar" text={can("vendas.entregas.criar") ? "Monte uma carga com as vendas faturadas." : "A carga montada pelo escritório aparece aqui e permanece no aparelho, mesmo sem conexão."} />
      ) : (
        <ul className="cp-rasc-lista">
          {abertas.map((c) => {
            const s = resumoSeparacao(c);
            return (
              <li key={c.id} className="cp-rasc-it">
                <Link to="/campo/entregas/$id" params={{ id: c.id }} className="cp-rasc-corpo" data-testid="entrega-carga">
                  <span className="cp-rasc-t"><b>Carga nº {c.numero}</b><span className={`cp-rasc-selo ${c.status === "em_rota" ? "ok" : ""}`}>{STATUS_CARGA[c.status]}</span></span>
                  <small>{c.paradas.length} {c.paradas.length === 1 ? "parada" : "paradas"} · {contagem(c.entregues, "entregue", "entregues")}{Number(c.a_receber) > 0 ? ` · receber ${brl(c.a_receber)}` : ""}</small>
                  {(c.status === "separando" || c.status === "pronta") && <small>Separação: {s.completas} de {nItens(s.linhas)}</small>}
                </Link>
                <CaretRight className="ic cp-rasc-seta" />
              </li>
            );
          })}
        </ul>
      )}
      {nova && (
        <NovaCarga
          e={e}
          onFechar={() => setNova(false)}
          onCriada={(c) => {
            setNova(false);
            void nav({ to: "/campo/entregas/$id", params: { id: c.id } });
          }}
        />
      )}
    </div>
  );
}

// ---------- Nova carga: escolher as vendas ----------

function NovaCarga({ e, onFechar, onCriada }: { e: Escopo; onFechar: () => void; onCriada: (c: Carga) => void }) {
  const { data: me } = useMe();
  const can = useCan();
  const toast = useToast();
  const [escolhidas, setEscolhidas] = useState<Record<string, boolean>>({});
  const [receber, setReceber] = useState<Record<string, boolean>>({});
  const [entregador, setEntregador] = useState(me?.funcionario_id ?? "");
  const [salvando, setSalvando] = useState(false);
  const enviar = useIntencao(); // ROB-48: o segundo toque em «Separar a carga» reusa a chave e não monta outra carga
  const lista = useQuery({ queryKey: ["entregas", "elegiveis"], queryFn: () => api.call(api.client.GET("/entregas/elegiveis", { params: { query: { per_page: 100 } } })) });
  const funcs = useFuncionarios({ enabled: can("cadastros.funcionarios.ver") });
  const itens = lista.data?.items ?? [];
  const marcadas = itens.filter((v) => escolhidas[v.pedido_id]);
  const total = marcadas.reduce((a, v) => a + Number(v.total), 0);
  const criar = async () => {
    setSalvando(true);
    try {
      const body = { entregador_id: entregador || undefined, paradas: marcadas.map((v) => ({ pedido_id: v.pedido_id, receber: receber[v.pedido_id] ?? Number(v.a_receber_sugerido) > 0 })) };
      const c = await enviar(body, (chave) => api.call(api.client.POST("/entregas", { params: { header: cabecalhoIdempotencia(chave) }, body })));
      await guardarCarga(e, { ...c, montada_aqui: true });
      onCriada(c);
    } catch (x) {
      toast((x as Error).message || "Não foi possível montar a carga.", "erro");
    } finally {
      setSalvando(false);
    }
  };
  return (
    <Sheet
      open
      onClose={onFechar}
      title="Nova carga"
      footer={
        <div className="assin-rodape">
          <button type="button" className="btn" onClick={onFechar}>Cancelar</button>
          <button type="button" className="btn primary" disabled={!marcadas.length || salvando || !entregador} onClick={() => void criar()} data-testid="entregas-separar">
            Separar a carga<ArrowRight className="ic" />
          </button>
        </div>
      }
    >
      <div className="ent-escolher">
        <p className="ent-sub">Vendas faturadas da loja ainda não entregues.</p>
        {can("cadastros.funcionarios.ver") && (
          <label className="ent-campo">Entregador
            <select value={entregador} onChange={(ev) => setEntregador(ev.target.value)} data-testid="entregas-entregador">
              <option value="">Selecione…</option>
              {ativosOuAtual(funcs.data?.items, entregador).map((f) => <option key={f.id} value={f.id}>{f.nome}</option>)}
            </select>
            <ErroOpcoes q={funcs} oque="os entregadores" />
          </label>
        )}
        <CorpoDaLista
          q={lista}
          oque="as vendas para entregar"
          vazio={itens.length === 0 ? <Empty title="Nenhuma venda para entregar" text="As vendas faturadas que ainda não foram entregues aparecem aqui." /> : null}
        >
          <ul className="ent-vendas">
            {itens.map((v) => {
              const on = !!escolhidas[v.pedido_id];
              const sug = Number(v.a_receber_sugerido) > 0;
              return (
                <li key={v.pedido_id} className={on ? "on" : ""}>
                  <label className="ent-venda">
                    <input type="checkbox" checked={on} onChange={(ev) => setEscolhidas({ ...escolhidas, [v.pedido_id]: ev.target.checked })} data-testid="entregas-venda" />
                    <span className="ent-venda-tx">
                      <b>nº {v.numero_venda} · {v.cliente_nome}</b>
                      <small>{v.bairro ? `${v.bairro} · ` : ""}{v.itens} {v.itens === 1 ? "item" : "itens"} · {v.pagamento || "sem parcela em aberto"}</small>
                    </span>
                    <b className="num">{brl(v.total)}</b>
                  </label>
                  {on && sug && (
                    <label className="ent-receber">
                      <input type="checkbox" checked={receber[v.pedido_id] ?? true} onChange={(ev) => setReceber({ ...receber, [v.pedido_id]: ev.target.checked })} />
                      Receber {brl(v.a_receber_sugerido)} na entrega
                    </label>
                  )}
                </li>
              );
            })}
          </ul>
        </CorpoDaLista>
        {marcadas.length > 0 && <p className="ent-total"><b>{marcadas.length}</b> {marcadas.length === 1 ? "venda" : "vendas"} · <b className="num">{brl(total)}</b></p>}
      </div>
    </Sheet>
  );
}

// ---------- A carga ----------

type Aba = "separar" | "rota";

function CampoCarga() {
  const { id } = useParams({ strict: false }) as { id: string };
  const { data: me } = useMe();
  const e = me ? escopoDe(me) : undefined;
  const cargas = useCargas(e);
  const carga = cargas?.find((c) => c.id === id);
  const [aba, setAba] = useState<Aba | null>(null);
  const atual: Aba = aba ?? (carga?.status === "separando" || carga?.status === "pronta" ? "separar" : "rota");
  const abas = useAbasTeclado<Aba>(["separar", "rota"], atual);
  if (!e || !cargas) return <div className="cp-centro"><Spinner /></div>;
  if (!carga) return <div className="cp-pg"><Empty icon={<Truck />} title="Carga não encontrada neste aparelho" text="Ela pode ter sido concluída ou cancelada. Volte à lista." action={<Link to="/campo/entregas" className="btn">Voltar às entregas</Link>} /></div>;
  return (
    <div className="cp-pg ent" data-testid="campo-carga" data-status={carga.status}>
      <Revisao e={e} />
      <div className="ent-cab">
        <Link to="/campo/entregas" className="ent-voltar">‹ Entregas</Link>
        <b>Carga nº {carga.numero}</b>
        <span className={`cp-rasc-selo ${carga.status === "em_rota" ? "ok" : ""}`}>{STATUS_CARGA[carga.status]}</span>
      </div>
      {carga.status === "cancelada" ? (
        <Empty title="Carga cancelada" text="O escritório cancelou esta carga." />
      ) : (
        <>
          <div className="ent-passos" role="tablist" aria-label="Passos da carga" {...abas.lista}>
            {([["separar", "Separar"], ["rota", "Rota"]] as const).map(([k, l]) => (
              <button key={k} type="button" role="tab" aria-selected={atual === k} className={atual === k ? "on" : ""} onClick={() => setAba(k)} data-testid={`carga-aba-${k}`} {...abas.aba(k)}>{l}</button>
            ))}
          </div>
          {atual === "separar" ? <Separar e={e} carga={carga} aoRota={() => setAba("rota")} /> : <Rota e={e} carga={carga} />}
        </>
      )}
    </div>
  );
}

// ---------- Separar ----------

function Separar({ e, carga, aoRota }: { e: Escopo; carga: Carga; aoRota: () => void }) {
  const toast = useToast();
  const avisar = useAvisarFalha(); // ROB-90: o aparelho que não guardou a ação avisa; nada de «registrado» sem estar na fila
  const { confirm, node } = useConfirm();
  const [leitor, setLeitor] = useState(false);
  const s = resumoSeparacao(carga);
  const emRota = carga.status === "em_rota" || carga.status === "concluida";
  const cargaRef = useRef(carga);
  cargaRef.current = carga;

  const ajustar = (id: string, valor: number) => void avisar(() => registrar(e, carga.id, { tipo: "separar", itens: [{ id, separado: arred(Math.max(0, valor), 3) }] }).then(() => undefined), "Não foi possível registrar a separação.")();
  const lerCodigo = (lido: string) => {
    const r = acharLinha(cargaRef.current, lido);
    if (!r.conhecido) return { ok: false, texto: `Código ${r.codigo} não está nesta carga.` };
    if (!r.linha) return { ok: false, texto: `Todas as unidades deste produto já foram separadas (${r.codigo}).` };
    const i = r.linha.ref;
    const antes = Number(i.separado);
    const novo = proximoSeparado(antes, Number(i.quantidade), 1); // ROB-95: 0.118 + 1 não sobe como 1.1179999999999999; ROB-98: nunca passa do pedido, que o servidor recusa
    void avisar(() => registrar(e, cargaRef.current.id, { tipo: "separar", itens: [{ id: i.id, separado: novo }] }).then(() => undefined), "Não foi possível registrar a separação.")();
    return { ok: true, texto: textoBipe(nomeLinha(i), antes, novo, Number(i.quantidade)) }; // «+0,8» quando só faltava isso para fechar a linha
  };
  const papel = avisar(async () => {
    const ok = await confirm("Conferência no papel concluída?", `As ${nItens(s.linhas)} (${qtdTexto(s.total)} unidades) são marcadas como separadas por você, às ${hora(new Date().toISOString())}. Se faltar algum item, ajuste a linha antes de sair.`, "Marcar todos e ir para a rota");
    if (!ok) return;
    await registrar(e, carga.id, { tipo: "papel" });
    toast("Todos os itens marcados como separados");
    aoRota();
  }, "Não foi possível marcar a separação.");
  return (
    <section className="ent-sep">
      {!emRota && (
        <div className="ent-acoes">
          <button type="button" className="btn primary" onClick={() => setLeitor(true)} data-testid="separar-bipar"><Barcode className="ic" />Ler itens</button>
          <button type="button" className="btn" onClick={() => void papel()} data-testid="separar-papel"><ClipboardText className="ic" />Conferido no papel</button>
        </div>
      )}
      <div className="ent-acoes">
        <button type="button" className="btn" onClick={() => (navigator.onLine ? imprimirDocumento(`/imprimir/separacao?id=${carga.id}&formato=a4`, undefined, avisoPopupBloqueado(toast)) : toast("Sem conexão: a lista da carga precisa de internet", "erro"))} data-testid="separar-lista">Lista da carga (todas as vendas)</button>
      </div>
      <p className="ent-prog" role="status"><b className="num">{qtdTexto(s.feitas)}</b> de <b className="num">{qtdTexto(s.total)}</b> unidades · {s.completas} de {nItens(s.linhas)} {plural(s.linhas, "completa", "completas")}{carga.conferida_papel ? " · conferida no papel" : ""}</p>
      {carga.paradas.map((p) => (
        <div key={p.id} className="ent-grupo">
          <h3>{p.cliente_nome}<small>venda nº {p.numero_venda}</small></h3>
          <ul className="ent-itens">
            {p.itens.map((i) => {
              const sep = Number(i.separado);
              const q = Number(i.quantidade);
              return (
                <LinhaProduto
                  key={i.id}
                  className={`lp-com-controle ${sep >= q ? "ok" : ""}`}
                  data-testid="separar-item"
                  foto={i.foto_id}
                  nome={<b>{i.nome}</b>}
                  secundaria={juntar(i.localizacao, i.variacao, sep >= q ? "separado" : `faltam ${qtdTexto(arred(q - sep, 3))}`)}
                  colunas={[
                    { titulo: "Pedido", valor: comUnidade(qtdTexto(q), i.unidade) },
                    {
                      titulo: "Separado",
                      valor: emRota ? qtdTexto(sep) : (
                        <span className="cp-stp ent-stp" role="group" aria-label={`Quantidade separada de ${nomeLinha(i)}`}>
                          <button type="button" aria-label="Diminuir um" onClick={() => ajustar(i.id, proximoSeparado(sep, q, -1))} disabled={sep <= 0}><Minus className="ic" /></button>
                          <b className="num" data-testid="separar-qtd">{qtdTexto(sep)}</b>
                          <button type="button" aria-label="Adicionar um" onClick={() => ajustar(i.id, proximoSeparado(sep, q, 1))} disabled={sep >= q}><Plus className="ic" /></button>
                        </span>
                      ),
                    },
                  ]}
                />
              );
            })}
            {p.itens.length === 0 && <li className="ok"><span className="ent-it-tx"><small>Só serviço: nada a separar.</small></span></li>}
          </ul>
        </div>
      ))}
      <p className="cp-nota">A separação registra apenas o que foi carregado no veículo: a venda, os valores e o estoque não são alterados.</p>
      <div className="ent-rodape">
        <button type="button" className="btn primary" onClick={aoRota} data-testid="separar-ir-rota">
          {s.completas < s.linhas ? `${plural(s.linhas - s.completas, "Pendente", "Pendentes")} ${nItens(s.linhas - s.completas)}: ir para a rota` : "Ir para a rota"}<ArrowRight className="ic" />
        </button>
      </div>
      <LeitorCodigo aberto={leitor} onFechar={() => setLeitor(false)} onNaoAchou={() => undefined} separacao={{ titulo: "Ler a carga", aoLer: lerCodigo }} />
      {node}
    </section>
  );
}

// ---------- Rota e paradas ----------

function Rota({ e, carga }: { e: Escopo; carga: Carga }) {
  const toast = useToast();
  const avisar = useAvisarFalha(); // ROB-90: o aparelho que não guardou a ação avisa; nada de «registrado» sem estar na fila
  const [aberta, setAberta] = useState<string | null>(null);
  const proxima = carga.paradas.find(paradaAberta);
  const parada = carga.paradas.find((p) => p.id === aberta);
  const rede = useRede();
  // erro-silencioso: a falha do mapa (com sinal) já aparece na carga, em <ErroMapaEntregas mapa={mapa} /> (a mesma faixa das Entregas de vendas); sem sinal nada aparece, offline não é erro
  const mapa = useMapaEntregas(!!carga.rota && rede.online); // sem sinal o mapa não carrega: a lista e as ações continuam

  const sair = avisar(async () => {
    await registrar(e, carga.id, { tipo: "sair" });
    toast("Carga em rota de entrega");
  }, "Não foi possível registrar a saída da carga.");
  const cheguei = avisar(async (p: Parada) => {
    const ponto = await lerPonto();
    await registrar(e, carga.id, { tipo: "chegou", parada: p.id, ponto });
    setAberta(p.id);
  }, "Não foi possível registrar a chegada.");
  if (carga.status === "concluida") {
    const voltou = carga.paradas.filter((p) => p.status === "nao_entregue");
    return (
      <section className="ent-fim" data-testid="carga-concluida">
        <Empty icon={<Truck />} title="Carga concluída" text={`${carga.entregues} ${carga.entregues === 1 ? "entregue" : "entregues"}${voltou.length ? ` · ${contagem(voltou.length, "voltou", "voltaram")} (${voltou.map((p) => `${p.cliente_nome}: ${p.motivo.toLowerCase()}`).join("; ")})` : ""}`} />
        {Number(carga.recebido) > 0 && <p className="ent-total">Recebido na entrega <b className="num">{brl(carga.recebido)}</b></p>}
        <Link to="/campo/entregas" className="btn">Voltar às entregas</Link>
      </section>
    );
  }
  return (
    <section className="ent-rota">
      <p className="ent-sub">{carga.paradas.length} {carga.paradas.length === 1 ? "parada" : "paradas"} · {contagem(carga.entregues, "entregue", "entregues")}{Number(carga.a_receber) > 0 ? ` · a receber ${brl(carga.a_receber)}` : ""}</p>
      {!rede.online && <p className="cp-offline"><Warning className="ic" />Sem conexão: os registros ficam salvos no aparelho e são enviados automaticamente.</p>}
      {carga.rota?.km != null && <p className="ent-sub" data-testid="rota-resumo"><b className="num">{numeroAte(carga.rota.km, 3)} km</b> · {duracao(carga.rota.minutos ?? 0)} de direção</p>}
      {carga.rota && <ErroMapaEntregas mapa={mapa} />}
      {carga.rota && mapa.data && (
        <Suspense fallback={<Spinner />}>
          <RotaCargaMapa carga={carga} tilesUrl={mapa.data.tiles_url} pmtilesUrl={mapa.data.pmtiles_url} atribuicao={mapa.data.atribuicao} altura={220} aoTocarParada={(id) => id !== "loja" && setAberta(id)} />
        </Suspense>
      )}
      {carga.status !== "em_rota" && (
        <button type="button" className="btn primary ent-sair" onClick={() => void sair()} data-testid="rota-sair"><Truck className="ic" />Sair para entrega</button>
      )}
      <ol className="ent-paradas">
        {carga.paradas.map((p, n) => (
          <li key={p.id} className={`ent-parada ${p.status}`} data-testid="parada" data-status={p.status}>
            <button type="button" className="ent-parada-corpo" onClick={() => setAberta(p.id)}>
              <span className="ent-n" aria-hidden="true">{p.status === "entregue" ? <Check className="ic" weight="bold" /> : n + 1}</span>
              <span className="ent-parada-tx">
                <b>{p.cliente_nome}</b>
                <small>{p.endereco || "Sem endereço cadastrado"}</small>
                <small>
                  {STATUS_PARADA[p.status]}{p.status === "entregue" ? ` · ${hora(p.concluida_em)}` : ""}
                  {p.status === "nao_entregue" ? `: ${p.motivo}` : ""}
                  {Number(p.a_receber) > 0 && p.status !== "entregue" && p.status !== "nao_entregue" ? ` · receber ${brl(p.a_receber)}` : ""}
                </small>
                {p.eta_min != null && p.status !== "entregue" && p.status !== "nao_entregue" && <small data-testid="parada-eta">{chegadaTexto(carga.saiu_em, p.eta_min)}</small>}
              </span>
            </button>
            {p === proxima && carga.status === "em_rota" && (
              <div className="ent-parada-ac">
                {p.navegar_url && <a className="btn sm" href={p.navegar_url} target="_blank" rel="noreferrer" data-testid="parada-navegar"><NavigationArrow className="ic" />Navegar</a>}
                {p.cliente_telefone && <a className="btn sm" href={`tel:${p.cliente_telefone.replace(/[^\d+]/g, "")}`}><Phone className="ic" />Ligar</a>}
                {p.status !== "chegou" && <button type="button" className="btn sm primary" onClick={() => void cheguei(p)} data-testid="parada-cheguei"><MapPin className="ic" />Registrar chegada</button>}
              </div>
            )}
          </li>
        ))}
      </ol>
      {parada && <ParadaSheet e={e} carga={carga} parada={parada} onFechar={() => setAberta(null)} />}
    </section>
  );
}

type Tela = "resumo" | "prova" | "falhou";

function ParadaSheet({ e, carga, parada, onFechar }: { e: Escopo; carga: Carga; parada: Parada; onFechar: () => void }) {
  const [tela, setTela] = useState<Tela>("resumo");
  const toast = useToast();
  const avisar = useAvisarFalha(); // ROB-90: o aparelho que não guardou a ação avisa; nada de «registrado» sem estar na fila
  const aberta = paradaAberta(parada);
  const emRota = carga.status === "em_rota" || carga.status === "pronta" || carga.status === "separando";
  const adiar = avisar(async () => {
    await registrar(e, carga.id, { tipo: "adiar", parada: parada.id, ponto: await lerPonto() });
    toast("Parada adiada para o fim da rota");
    onFechar();
  }, "Não foi possível adiar a parada.");
  return (
    <Sheet open onClose={onFechar} title={tela === "prova" ? "Prova de entrega" : tela === "falhou" ? "Não entregue" : parada.cliente_nome}>
      {tela === "prova" ? (
        <Prova e={e} carga={carga} parada={parada} onVoltar={() => setTela("resumo")} onFim={onFechar} />
      ) : tela === "falhou" ? (
        <Falhou e={e} carga={carga} parada={parada} onVoltar={() => setTela("resumo")} onFim={onFechar} />
      ) : (
        <div className="ent-ps">
          {Number(parada.a_receber) > 0 && <p className="ent-receber-faixa"><b>Receber na entrega</b><b className="num">{brl(parada.a_receber)}</b></p>}
          <p className="ent-ps-info">Venda nº {parada.numero_venda} · {parada.itens.length} {parada.itens.length === 1 ? "linha" : "linhas"} · {brl(parada.total_venda)}<br />{parada.endereco}</p>
          {parada.porta_lat != null && <p className="ent-porta"><MapPin className="ic" />Ponto de entrega salvo: o mapa passa a indicar este local.</p>}
          {aberta && emRota ? (
            <div className="ent-ps-ac">
              <button type="button" className="btn primary" onClick={() => setTela("prova")} data-testid="parada-entregue"><Check className="ic" />Entregue</button>
              <button type="button" className="btn" onClick={() => setTela("falhou")} data-testid="parada-falhou"><X className="ic" />Não entregue</button>
              <button type="button" className="btn" onClick={() => void adiar()} data-testid="parada-adiar"><ClockCountdown className="ic" />Adiar para mais tarde</button>
            </div>
          ) : (
            <p className="ent-ps-info">{STATUS_PARADA[parada.status]}{parada.recebeu_nome ? ` · recebeu ${parada.recebeu_nome}` : ""}{parada.motivo ? ` · ${parada.motivo}` : ""}</p>
          )}
        </div>
      )}
    </Sheet>
  );
}

function Prova({ e, carga, parada, onVoltar, onFim }: { e: Escopo; carga: Carga; parada: Parada; onVoltar: () => void; onFim: () => void }) {
  const toast = useToast();
  const avisar = useAvisarFalha(); // ROB-90: o aparelho que não guardou a ação avisa; nada de «registrado» sem estar na fila
  const prova = useProvaEntrega(parada.a_receber);
  const confirmar = avisar(
    () =>
      prova.confirmar(async (dados) => {
        const acao: Acao = { tipo: "entregar", parada: parada.id, ...dados, ponto: await lerPonto() };
        await registrar(e, carga.id, acao);
        toast("Entrega registrada");
        onFim();
      }),
    "Não foi possível registrar a entrega.",
  );
  return (
    <div className="ent-prova" data-testid="prova">
      <CamposProva prova={prova} variante="campo" />
      <div className="assin-rodape">
        <button type="button" className="btn" onClick={onVoltar} disabled={prova.salvando}>Voltar</button>
        <ConfirmarProva prova={prova} type="button" onClick={() => void confirmar()} />
      </div>
    </div>
  );
}

function Falhou({ e, carga, parada, onVoltar, onFim }: { e: Escopo; carga: Carga; parada: Parada; onVoltar: () => void; onFim: () => void }) {
  const toast = useToast();
  const avisar = useAvisarFalha(); // ROB-90: o aparelho que não guardou a ação avisa; nada de «registrado» sem estar na fila
  const [motivo, setMotivo] = useState("");
  const [depois, setDepois] = useState<"tentar_hoje" | "voltar">("tentar_hoje");
  const [foto, setFoto] = useState<string | null>(null);
  const [salvando, setSalvando] = useState(false);
  const registrarFalha = avisar(async () => {
    if (!motivo || salvando) return;
    setSalvando(true);
    try {
      await registrar(e, carga.id, { tipo: "nao-entregue", parada: parada.id, motivo, depois, foto: foto ?? undefined, ponto: await lerPonto() });
      toast(depois === "voltar" ? "Registrado: a mercadoria será devolvida" : "Registrado: transferido para o fim da rota");
      onFim();
    } finally {
      setSalvando(false);
    }
  }, "Não foi possível registrar a ocorrência.");
  // foto que não abre não apaga a anterior: a pessoa fica com a prova que já tinha
  const trocarFoto = async (f?: File) => {
    if (!f) return;
    try {
      setFoto(await reduzirFoto(f));
    } catch {
      toast("Não foi possível ler a foto. Tire outra ou prossiga sem ela.", "erro");
    }
  };
  return (
    <div className="ent-prova" data-testid="falhou">
      <p className="ent-rot">Descrição do problema</p>
      <div className="cp-chips" role="group" aria-label="Motivo">
        {MOTIVOS_NAO_ENTREGUE.map((m) => <button key={m} type="button" className={`cp-chip ${motivo === m ? "on" : ""}`} aria-pressed={motivo === m} onClick={() => setMotivo(m)}>{m}</button>)}
      </div>
      <label className="btn sm ent-foto-btn">
        <Camera className="ic" />{foto ? "Foto anexada · alterar" : "Foto da porta fechada (opcional)"}
        <input type="file" accept="image/*" capture="environment" hidden onChange={(ev) => void trocarFoto(ev.target.files?.[0])} data-testid="falhou-foto" />
      </label>
      <p className="ent-rot">Próximo passo</p>
      <div className="ent-opcoes" role="radiogroup" aria-label="Destino da mercadoria" {...radiosTeclado()}>
        {([["tentar_hoje", "Tentar novamente hoje", "Transferido para o fim da rota"], ["voltar", "Retornar com a mercadoria", "Será incluída em uma próxima carga"]] as const).map(([k, a, b]) => (
          <button key={k} type="button" role="radio" aria-checked={depois === k} className={depois === k ? "on" : ""} onClick={() => setDepois(k)}><b>{a}</b><small>{b}</small></button>
        ))}
      </div>
      <div className="assin-rodape">
        <button type="button" className="btn" onClick={onVoltar} disabled={salvando}>Voltar</button>
        <button type="button" className="btn primary" disabled={!motivo || salvando} onClick={() => void registrarFalha()} data-testid="falhou-registrar">Registrar</button>
      </div>
    </div>
  );
}


