import { msgErro, temErrosDeCampo } from "../../lib/erro";
import "./integracoes.css";
import { CORREIOS, FreteConfig, JADLOG } from "./FreteConfig";
import { MercadoPagoConfig } from "./MercadoPagoConfig";
import { WhatsAppOficialConfig } from "./WhatsAppOficialConfig";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { ArrowRight, CheckCircle, Coins, FileText, Globe, Key, MagnifyingGlass, PlugsConnected, Plus, ShieldCheck, User, Warning, X, type Icon } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useRouter, useRouterState } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import { dataHoraBR } from "../../lib/format";
import { haTempo } from "../../lib/datas";
import { api, useCan, useMe } from "../../lib/session";
import { consumirVoltar, guardarVoltar, type QuemVolta } from "../../lib/voltar-central";
import { Button, Drawer, Empty, Field, Input, Modal, Select, Spinner, Tabs, useConfirm, useToast } from "../../ui/ui";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { ComMicrofone } from "../../ui/Microfone";
import { usePerguntaNoCelular } from "../secoesNoCelular";
import { TituloDaSecao } from "../configCabeca";

// INT-00: Central de integrações. O Mercado Livre e o Banco Inter vêm do módulo deles (somente leitura); as novas conectam aqui.
// Plano e prévia aprovada: docs/modulos/integracoes.md e design/integracoes-preview.html.

type Cartao = Schemas["IntegCartao"];
type Detalhe = Schemas["IntegDetalhe"];
type Conexao = Schemas["IntegConexao"];


const ESTADO: Record<string, { classe: string; acao: string }> = {
  conectada: { classe: "s-ok", acao: "Gerenciar" },
  disponivel: { classe: "s-info", acao: "Conectar" },
  erro: { classe: "s-cancel", acao: "Reconectar" },
  em_breve: { classe: "s-draft", acao: "Avisar-me" },
  requer_contrato: { classe: "s-wait", acao: "Ver como contratar" },
};
const TONS: Record<string, string> = { google_agenda: "t2", outlook_agenda: "t1", gmail: "t3", outlook: "t1", ml: "t2", inter: "t2", mp: "t1", me: "t1", correios: "t3", jadlog: "t4", serasa: "t3", mdfe: "t1", nuvem: "t4", stone: "t4", cielo: "t2", rede: "t3", getnet: "t1", pagseguro: "t1", zapier: "t3", make: "t2", n8n: "t1" };
const ICONES: Record<string, Icon> = { user: User, coin: Coins, key: Key, shield: ShieldCheck, contract: FileText, doc: FileText, globe: Globe };
const SITUACOES = [
  ["todos", "Todas as situações"],
  ["conectada", "Conectadas"],
  ["disponivel", "Disponíveis"],
  ["erro", "Com erro"],
  ["em_breve", "Em breve"],
  ["requer_contrato", "Requerem contrato"],
] as const;

const Selo = ({ t }: { t: string }) => <span className={`int-tag ${t === "Em alta" ? "hot" : t.startsWith("Fiscal") ? "nat" : ""}`}>{t}</span>;
const Estado = ({ c }: { c: Pick<Cartao, "estado" | "estado_rotulo"> }) => <span className={`status ${ESTADO[c.estado]?.classe ?? ""}`}>{c.estado_rotulo}</span>;
const Mono = ({ c, grande }: { c: Pick<Cartao, "id" | "monograma">; grande?: boolean }) => (
  <span className={`int-mono ${TONS[c.id] ?? ""} ${grande ? "lg" : ""}`} aria-hidden="true">
    {c.monograma}
  </span>
);
const quando = (iso?: string | null) => haTempo(iso, { depoisDe: "data" });

export function Integracoes() {
  const can = useCan();
  const [q, setQ] = useState("");
  const [cat, setCat] = useState("Todas");
  const [st, setSt] = useState("todos");
  // «?app=mp» abre direto a gaveta do aplicativo (Ctrl K e avisos de telas que dependem de uma integração)
  const appDaUrl = useRouterState({ select: (s) => (s.location.search as Record<string, unknown>).app as string | undefined });
  const [aberto, setAberto] = useState<string | null>(appDaUrl ?? null);
  useEffect(() => {
    if (appDaUrl) setAberto(appDaUrl);
  }, [appDaUrl]);
  const [sugerir, setSugerir] = useState(false);
  const [lista, setLista] = useState(false);
  // volta do OAuth («?conexao=ok|erro&mensagem=…»): avisa e limpa o endereço
  const toast = useToast();
  const router = useRouter();
  const me = useMe().data;
  const quem: QuemVolta | null = me ? { userId: me.user_id, tenant: me.empresa } : null;
  const tratou = useRef(false);
  useEffect(() => {
    if (!quem || tratou.current) return;
    tratou.current = true;
    const q = new URLSearchParams(window.location.search);
    const r = q.get("conexao");
    // volta do OAuth: o endereço já não traz «voltar», vale o guardado; chegada normal com «?app»: guarda o novo ou apaga o velho
    if (!r) {
      guardarVoltar(q.get("app"), q.get("voltar"), quem);
      return;
    }
    toast(q.get("mensagem") || (r === "ok" ? "Conta conectada." : "Não foi possível conectar."), r === "ok" ? "ok" : "erro");
    const app = q.get("app");
    if (r === "ok") {
      const volta = consumirVoltar(app, quem);
      if (volta) {
        router.history.replace(volta);
        return;
      }
    }
    void router.navigate({ to: "/configuracoes/integracoes", search: (app ? { app } : {}) as never, replace: true });
    // eslint-disable-next-line react-hooks/exhaustive-deps -- lê o retorno da conexão uma vez, quando o usuário chega
  }, [quem?.userId]);
  const cat$ = useQuery({ queryKey: ["integracoes", "catalogo"], queryFn: () => api.call(api.client.GET("/integracoes/catalogo")) });
  // sem isto a falha deixava o Spinner girando para sempre (TD-ERRO-LISTAS-e)
  if (!cat$.data && estadoDaLista(cat$, false) === "erro") return <ErroCarregar q={cat$} oque="as integrações" />;
  if (cat$.isLoading || !cat$.data) return <Spinner />;
  const d = cat$.data;
  const filtrado = q !== "" || cat !== "Todas" || st !== "todos";
  const itens = d.items.filter((a) => (cat === "Todas" || a.categoria === cat) && (st === "todos" || a.estado === st) && (!q || `${a.nome} ${a.categoria} ${a.descricao}`.toLowerCase().includes(q.toLowerCase())));
  const limpar = () => {
    setQ("");
    setCat("Todas");
    setSt("todos");
  };
  const grupo = (titulo: string, estados: string[], sub?: string) => {
    const l = itens.filter((a) => estados.includes(a.estado));
    return l.length ? (
      <section key={titulo} aria-label={titulo}>
        <div className="int-gh"><h2>{titulo}</h2><span>{sub ?? l.length}</span></div>
        <div className="int-apps">{l.map((a) => <CartaoApp key={a.id} a={a} aoAbrir={() => setAberto(a.id)} />)}</div>
      </section>
    ) : null;
  };
  return (
    <>
      <TituloDaSecao titulo="Integrações" mesa={
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Configurações</div>
          <h1>Integrações</h1>
        </div>
        <div className="actions">
          {d.admin_produto && <button className="btn" onClick={() => setLista(true)} data-testid="int-sugestoes-recebidas">Sugestões recebidas</button>}
          <button className="btn" onClick={() => setSugerir(true)} data-testid="int-sugerir"><Plus className="ic" /> Sugerir integração</button>
        </div>
      </div>
      }>
          {d.admin_produto && <button className="btn" onClick={() => setLista(true)} data-testid="int-sugestoes-recebidas">Sugestões recebidas</button>}
          <button className="btn" onClick={() => setSugerir(true)} data-testid="int-sugerir"><Plus className="ic" /> Sugerir integração</button>
      </TituloDaSecao>
      <p className="int-intro">Conecte o Nitrous aos serviços já utilizados pela sua empresa. O estado de cada um fica reunido em um único local; as telas de uso permanecem nos mesmos módulos.</p>
      <div className="int-sum">
        <div className="int-sum-i"><CheckCircle className="ic" /><div><b>{d.conectadas}</b><small>Conectadas</small></div></div>
        <div className={`int-sum-i ${d.pedem_atencao ? "warn" : ""}`}><Warning className="ic" /><div><b>{d.pedem_atencao}</b><small>Exigem atenção</small></div></div>
        <div className="int-sum-i"><PlugsConnected className="ic" /><div><b>{d.disponiveis}</b><small>Disponíveis</small></div></div>
      </div>
      <div className="int-filtros">
        <label className="int-busca">
          <MagnifyingGlass className="ic" />
          <ComMicrofone aoTexto={setQ}>
            <input type="search" placeholder="Buscar integração" aria-label="Buscar integração" value={q} onChange={(e) => setQ(e.target.value)} />
          </ComMicrofone>
        </label>
        <Select aria-label="Situação" value={st} onChange={(e) => setSt(e.target.value)} options={SITUACOES.map(([value, label]) => ({ value, label }))} />
      </div>
      <div className="int-chips" role="group" aria-label="Categorias">
        {["Todas", ...d.categorias].map((c) => (
          <button key={c} type="button" className="int-chip" aria-pressed={cat === c} onClick={() => setCat(c)}>
            {c}
            <small>{c === "Todas" ? d.items.length : d.items.filter((a) => a.categoria === c).length}</small>
          </button>
        ))}
      </div>
      <div id="int-lista" data-testid="int-lista">
        {!itens.length ? (
          <Empty title="Nenhuma integração encontrada" text="Tente outro nome ou limpe os filtros. Caso não encontre a integração desejada, sugira uma abaixo." action={<button className="btn sm" onClick={limpar}>Limpar filtros</button>} />
        ) : filtrado ? (
          <section aria-label="Resultado">
            <div className="int-gh"><h2>{cat === "Todas" ? "Resultado" : cat}</h2><span>{itens.length} {itens.length === 1 ? "integração" : "integrações"}</span><button type="button" onClick={limpar}>Limpar filtros</button></div>
            <div className="int-apps">{itens.map((a) => <CartaoApp key={a.id} a={a} aoAbrir={() => setAberto(a.id)} />)}</div>
          </section>
        ) : (
          <>
            {grupo("Conectadas", ["conectada", "erro"], `${d.conectadas} ativas`)}
            {grupo("Disponíveis para conectar", ["disponivel", "requer_contrato"])}
            {grupo("Em breve", ["em_breve"])}
          </>
        )}
      </div>
      <section className="int-sugira">
        <div><h3>Não encontrou a integração desejada?</h3><p>Sugira uma integração para avaliação da nossa equipe.</p></div>
        <button className="btn" onClick={() => setSugerir(true)}>Sugerir integração</button>
      </section>
      <DetalheApp id={aberto} onClose={() => setAberto(null)} onSugerir={() => setSugerir(true)} podeVer={can("integracoes.ver")} />
      <SugerirModal open={sugerir} onClose={() => setSugerir(false)} />
      {d.admin_produto && <SugestoesRecebidas open={lista} onClose={() => setLista(false)} />}
    </>
  );
}

function CartaoApp({ a, aoAbrir }: { a: Cartao; aoAbrir: () => void }) {
  const e = ESTADO[a.estado];
  const nota =
    a.estado === "conectada" || a.estado === "erro" ? (
      <span className={`int-nota ${a.aviso ? "warn" : ""}`}>{a.aviso ? <><Warning className="ic" /> {a.aviso}</> : `Última sincronização ${a.ultima_sync ? quando(a.ultima_sync) : "agora"}`}</span>
    ) : (
      <span className="int-nota" />
    );
  return (
    <article className="int-app" tabIndex={0} role="button" data-testid={`int-app-${a.id}`} aria-label={`${a.nome}, ${a.categoria}, ${a.estado_rotulo}`} onClick={aoAbrir} onKeyDown={(ev) => (ev.key === "Enter" || ev.key === " ") && (ev.preventDefault(), aoAbrir())}>
      <Mono c={a} />
      <div className="int-info">
        <h3>{a.nome}{a.selos.map((t) => <Selo key={t} t={t} />)}</h3>
        <div className="int-cat">{a.categoria}</div>
      </div>
      <span className="int-stt"><Estado c={a} /></span>
      <p>{a.descricao}</p>
      <div className="int-foot">
        {nota}
        <button type="button" className={`btn sm ${a.estado === "disponivel" || a.estado === "erro" ? "primary" : ""}`} tabIndex={-1} onClick={(ev) => { ev.stopPropagation(); aoAbrir(); }}>{e.acao}</button>
      </div>
    </article>
  );
}

// ---------- Gaveta de detalhe ----------
type Aba = "geral" | "conexao" | "atividade";

function DetalheApp({ id, onClose, onSugerir, podeVer }: { id: string | null; onClose: () => void; onSugerir: () => void; podeVer: boolean }) {
  const [aba, setAba] = useState<Aba>("geral");
  const [ultimo, setUltimo] = useState<string | null>(id);
  useEffect(() => {
    if (id) {
      setUltimo(id);
      setAba("geral");
    }
  }, [id]);
  const det = useQuery({
    queryKey: ["integracoes", "detalhe", ultimo],
    enabled: !!ultimo && podeVer,
    queryFn: () => api.call(api.client.GET("/integracoes/provedores/{provedor}", { params: { path: { provedor: ultimo! } } })),
  });
  const d = det.data;
  return (
    <Drawer open={!!id} onClose={onClose} label={d ? `Integração ${d.nome}` : "Integração"}>
      {d ? (
        <>
          <div className="drawer-head">
            <div className="row1">
              <Mono c={d} grande />
              <div className="int-dt">
                <h2>{d.nome} <Estado c={d} /></h2>
                <p>{d.categoria}{d.selos.length ? ` · ${d.selos.join(", ")}` : ""}</p>
              </div>
              <div className="tools">
                <button className="icon-btn" onClick={onClose} aria-label="Fechar"><X className="ic" /></button>
              </div>
            </div>
          </div>
          <div className="drawer-body int-corpo">
            <Tabs<Aba> items={[{ value: "geral", label: "Visão geral" }, { value: "conexao", label: "Conexão" }, { value: "atividade", label: "Atividade" }]} value={aba} onChange={setAba} />
            {aba === "geral" && <AbaGeral d={d} />}
            {aba === "conexao" && <AbaConexao d={d} onSugerir={onSugerir} />}
            {aba === "atividade" && <AbaAtividade d={d} />}
          </div>
        </>
      ) : det.isLoading ? (
        <div className="int-corpo"><Spinner /></div>
      ) : estadoDaLista(det, false) === "erro" ? (
        <div className="int-corpo"><ErroCarregar q={det} oque="a integração" /></div>
      ) : null}
    </Drawer>
  );
}

function AbaGeral({ d }: { d: Detalhe }) {
  return (
    <div className="int-aba">
      <p className="int-desc">{d.descricao}</p>
      {d.fase && <p className="int-fase"><b>Situação:</b> {d.fase}</p>}
      {d.faz.length > 0 && (
        <div className="int-sec">
          <h5>Funcionalidades</h5>
          <ul className="int-ul">{d.faz.map((f) => <li key={f}><CheckCircle className="ic" />{f}</li>)}</ul>
        </div>
      )}
      {d.guia.length > 0 && (
        <div className="int-sec" data-testid="int-guia">
          <h5>Passos para a conexão</h5>
          <ol className="int-passos">
            {d.guia.map((p) => <li key={p.titulo}><b>{p.titulo}</b><span>{p.texto}</span></li>)}
          </ol>
        </div>
      )}
      {d.precisa.length > 0 && (
        <div className="int-sec">
          <h5>Requisitos</h5>
          <div className="int-need">
            {d.precisa.map((n) => {
              const I = ICONES[n.icone] ?? Key;
              return <div key={n.titulo} className="int-nd"><I className="ic" /><div><b>{n.titulo}</b><span>{n.texto}</span></div></div>;
            })}
          </div>
        </div>
      )}
      {d.onde.length > 0 && (
        <div className="int-sec">
          <h5>Locais de exibição no Nitrous</h5>
          <ul className="int-onde">{d.onde.map((o) => <li key={o.rotulo}>{o.rotulo}</li>)}</ul>
        </div>
      )}
    </div>
  );
}

function AbaConexao({ d, onSugerir }: { d: Detalhe; onSugerir: () => void }) {
  const toast = useToast();
  const qc = useQueryClient();
  const router = useRouter();
  const { confirm, node } = useConfirm();
  const me = useMe().data;
  const quem: QuemVolta = { userId: me?.user_id ?? "", tenant: me?.empresa ?? "" };
  const [ocupado, setOcupado] = useState("");
  const [campos, setCampos] = useState<Schemas["Campo"][] | null>(null);
  const [trocando, setTrocando] = useState<Conexao | null>(null); // troca as chaves sem desconectar
  const envio = usePerguntaNoCelular();
  const recarregar = () => Promise.all([qc.invalidateQueries({ queryKey: ["integracoes"] })]);
  const erros = d.conexoes_lista.filter((c) => c.estado !== "conectada");

  async function conectar() {
    setOcupado("iniciar");
    try {
      const r = await api.call(api.client.POST("/integracoes/provedores/{provedor}/conexoes/iniciar", { params: { path: { provedor: d.id } }, body: {} }));
      if (r.tipo === "oauth" && r.url) window.location.assign(r.url);
      else if (r.tipo === "chaves") setCampos(r.campos ?? []);
      else if (r.tipo === "existente" && r.rota) {
        await router.navigate({ to: r.rota } as never);
      }
    } catch (e) {
      toast(msgErro(e, "Não foi possível começar a conexão."), "erro");
    } finally {
      setOcupado("");
    }
  }
  async function avisarMe() {
    setOcupado("avisar");
    try {
      await api.call(api.client.POST("/integracoes/sugestoes", { body: { nome: d.nome, tipo: "interesse", para_que: "Avisar-me quando estiver disponível." } }));
      toast("Registrado: você será avisado quando estiver disponível.");
    } catch (e) {
      toast(msgErro(e, "Não foi possível registrar o aviso."), "erro");
    } finally {
      setOcupado("");
    }
  }
  async function exemplo(c: Conexao) {
    if (!(await envio.perguntar("Enviar um exemplo?", `O Nitrous envia um evento de exemplo para ${c.apelido}.`, "Enviar exemplo"))) return;
    setOcupado(c.id + "exemplo");
    try {
      const r = await api.call(api.client.POST("/automacao/assinaturas/{id}/exemplo", { params: { path: { id: c.id } } }));
      toast(r.entregue ? "Exemplo enviado: confira na plataforma." : `O destino não recebeu: ${r.erro ?? "sem resposta"}`, r.entregue ? "ok" : "erro");
      await recarregar();
    } catch (e) {
      toast(msgErro(e, "Não foi possível enviar o exemplo."), "erro");
    } finally {
      setOcupado("");
    }
  }
  async function acao(c: Conexao, nome: "testar" | "desconectar") {
    if (nome === "desconectar" && !(await confirm(`Desconectar ${c.apelido}?`, "As credenciais armazenadas são excluídas. É possível conectar novamente a qualquer momento.", "Desconectar", true))) return;
    setOcupado(c.id + nome);
    try {
      if (nome === "testar") {
        const r = await api.call(api.client.POST("/integracoes/conexoes/{id}/testar", { params: { path: { id: c.id } } }));
        toast(r.estado === "conectada" ? "Conexão funcionando." : `Com erro: ${r.erro ?? "o serviço recusou."}`, r.estado === "conectada" ? "ok" : "erro");
      } else {
        await api.call(api.client.POST("/integracoes/conexoes/{id}/desconectar", { params: { path: { id: c.id } } }));
        toast("Desconectada.");
      }
      await recarregar();
    } catch (e) {
      toast(msgErro(e, "Não foi possível concluir."), "erro");
    } finally {
      setOcupado("");
    }
  }

  const automacao = d.fonte === "automacao";
  const existente = d.fonte === "canais" || d.fonte === "bancos_api" || d.fonte === "arquivo" || d.fonte === "nativo" || automacao;
  const podeConectar = d.pode_configurar && d.conector_pronto && d.fonte !== "nativo" && d.fonte !== "arquivo" && !automacao && !d.aguardando_credenciais; // arquivo: só o atalho para a tela do módulo
  const faltaConector = d.fonte === "generica" && !d.conector_pronto;
  return (
    <div className="int-aba">
      {node}
      {envio.node}
      {erros.length > 0 && <div className="int-callout dan" role="alert"><Warning className="ic" /><div><b>{erros[0].apelido} exige atenção</b>{erros[0].erro || "Reconecte para retomar a sincronização."}</div></div>}
      {d.fonte === "nativo" && <div className="int-callout"><ShieldCheck className="ic" /><div><b>Documento do próprio Nitrous</b>O MDF-e é emitido pelo Fiscal, como a NF-e: não há conexão a configurar aqui. Use o botão abaixo para abrir a tela correspondente.</div></div>}
      {d.estado === "requer_contrato" && <div className="int-callout warn"><FileText className="ic" /><div><b>Requer contrato próprio</b>O contrato é da sua empresa. {d.custo}</div></div>}
      {d.fatos.length > 0 && <dl className="int-facts">{d.fatos.map((f) => <div key={f.rotulo}><dt>{f.rotulo}</dt><dd>{f.rotulo.startsWith("Última") ? quando(f.valor) : f.valor}</dd></div>)}</dl>}
      {d.conexoes_lista.length > 0 && (
        <ul className="int-conexoes" aria-label="Conexões">
          {d.conexoes_lista.map((c) => (
            <li key={c.id}>
              <div>
                <b>{c.apelido}</b>
                <small>{c.ambiente === "sandbox" ? "Teste (sandbox)" : "Produção"}{c.ultima_sync ? ` · ${quando(c.ultima_sync)}` : ""}</small>
                {c.atencao && <small className="warn">{c.atencao}</small>}
              </div>
              <span className={`status ${c.estado === "conectada" ? "s-ok" : "s-cancel"}`}>{c.estado === "conectada" ? "Conectada" : "Com erro"}</span>
              {automacao && d.pode_configurar && (
                <span className="int-acoes">
                  <Button className="sm" carregando={ocupado === c.id + "exemplo"} onClick={() => exemplo(c)} data-testid="int-enviar-exemplo">Enviar exemplo</Button>
                </span>
              )}
              {c.gerenciavel_aqui && d.pode_configurar && (
                <span className="int-acoes">
                  <Button className="sm" carregando={ocupado === c.id + "testar"} onClick={() => acao(c, "testar")}>Testar</Button>
                  {d.fonte === "generica" && d.conector_pronto && d.campos.length > 0 && <button type="button" className="btn sm" onClick={() => { setCampos(null); setTrocando(c); }} data-testid="int-trocar-credenciais">Alterar credenciais</button>}
                  <Button className="sm" carregando={ocupado === c.id + "desconectar"} onClick={() => acao(c, "desconectar")}>Desconectar</Button>
                </span>
              )}
            </li>
          ))}
        </ul>
      )}
      {/* junto da lista que a abriu: abaixo das configurações do provedor o formulário nascia fora da tela */}
      {trocando && <FormChaves key={trocando.id} d={d} campos={d.campos} conexao={trocando} aoFechar={() => setTrocando(null)} aoSalvar={async () => { setTrocando(null); await recarregar(); }} />}
      {d.id === "mp" && d.conexoes_lista.length > 0 && <MercadoPagoConfig />}
      {d.id === "whatsapp_oficial" && <WhatsAppOficialConfig />}
      {[["correios", CORREIOS], ["jadlog", JADLOG]].map(([id, perfil]) => d.id === id && d.conexoes_lista.filter((c) => c.estado === "conectada" || c.estado === "erro").slice(0, 1).map((c) => <FreteConfig key={`${c.id}:${JSON.stringify(c.config ?? {})}`} perfil={perfil as typeof CORREIOS} conexao={c} pode={d.pode_configurar} />))}
      {(d.id === "gmail" || d.id === "outlook") && d.conexoes_lista.length > 0 && (
        <div className="int-form" data-testid="email-oauth-config">
          <h5>Usar para os e-mails da empresa</h5>
          <p className="int-hint">Conectar não altera o remetente dos e-mails. Selecione «{d.nome}» em Configurações › E-mails › Enviar e-mails por; lá também fica o e-mail de teste.</p>
          <Link to={"/configuracoes/emails" as never} className="btn" data-testid="email-oauth-abrir">Abrir Configurações › E-mails <ArrowRight className="ic" /></Link>
        </div>
      )}
      {campos && <FormChaves d={d} campos={campos} aoFechar={() => setCampos(null)} aoSalvar={async () => { setCampos(null); await recarregar(); const volta = consumirVoltar(d.id, quem); if (volta) router.history.push(volta); }} />}
      {!campos && !trocando && (
        <div className="int-acts">
          {existente && d.rota_config && (
            <Link to={d.rota_config as never} className="btn">Abrir {d.rotulo_config ?? "a tela do módulo"} <ArrowRight className="ic" /></Link>
          )}
          {automacao && <Link to={"/configuracoes/webhooks" as never} className="btn">Ver os webhooks <ArrowRight className="ic" /></Link>}
          {podeConectar && (d.estado !== "conectada" || !existente) && d.fonte !== "nativo" && (
            <Button className="primary" carregando={ocupado === "iniciar"} onClick={conectar} data-testid="int-conectar">
              {d.estado === "erro" ? "Reconectar" : d.estado === "conectada" ? "Conectar outra conta" : "Conectar"}
            </Button>
          )}
          {!d.pode_configurar && d.estado !== "em_breve" && d.fonte !== "nativo" && <p className="int-hint">Solicite ao administrador da empresa a permissão «Conectar integrações»{d.permissao_origem ? ` e a do módulo de origem` : ""}.</p>}
          {d.aguardando_credenciais && d.estado !== "em_breve" && <p className="int-hint" data-testid="int-aguardando">Aguardando credenciais: o aplicativo do Nitrous em {d.nome} ainda não foi registrado neste servidor. Após o registro, o botão «Conectar» aparece aqui.</p>}
          {faltaConector && d.estado !== "em_breve" && <p className="int-hint" data-testid="int-preparando">A conexão com {d.nome} está em preparação e estará disponível em breve. É possível solicitar um aviso.</p>}
          {(d.estado === "em_breve" || faltaConector) && d.fonte !== "nativo" && <Button carregando={ocupado === "avisar"} onClick={avisarMe} data-testid="int-avisar">Avisar-me</Button>}
          {podeConectar && d.id === "mp" && d.campos.length > 0 && <button className="btn ghost" onClick={() => setCampos(d.campos)} data-testid="int-token-avancado">Usar token de acesso (avançado)</button>}
          <button className="btn ghost" onClick={onSugerir}>Sugerir outra integração</button>
        </div>
      )}
    </div>
  );
}

/** Sem `conexao` é a primeira conexão; com ela, troca as chaves (o que está guardado nunca vem para a tela). */
function FormChaves({ d, campos, conexao, aoFechar, aoSalvar }: { d: Detalhe; campos: Schemas["Campo"][]; conexao?: Conexao; aoFechar: () => void; aoSalvar: () => Promise<void> }) {
  const toast = useToast();
  const [v, setV] = useState<Record<string, string>>({});
  const [ambiente, setAmbiente] = useState("producao");
  const [erros, setErros] = useState<Record<string, string>>({});
  const [salvando, setSalvando] = useState(false);
  async function salvar() {
    setSalvando(true);
    setErros({});
    try {
      if (conexao) {
        const r = await api.call(api.client.PUT("/integracoes/conexoes/{id}/credenciais", { params: { path: { id: conexao.id } }, body: { campos: v } }));
        toast(r.atencao ? `Credenciais alteradas. ${r.atencao}` : "Credenciais alteradas.");
      } else {
        await api.call(api.client.POST("/integracoes/provedores/{provedor}/conexoes", { params: { path: { provedor: d.id } }, body: { ambiente: ambiente as "producao", campos: v } }));
        toast("Conectada.");
      }
      await aoSalvar();
    } catch (e) {
      if (e instanceof ApiError && temErrosDeCampo(e)) setErros(e.fields);
      toast(msgErro(e, conexao ? "Não foi possível alterar as credenciais." : "Não foi possível conectar."), "erro");
    } finally {
      setSalvando(false);
    }
  }
  return (
    <form className="int-form" onSubmit={(e) => { e.preventDefault(); void salvar(); }}>
      <h5>{conexao ? `Alterar as credenciais de ${conexao.apelido}` : `Conectar ${d.nome}`}</h5>
      {campos.map((c, i) => (
        <Field key={c.nome} label={c.rotulo} req={c.obrigatorio} hint={c.ajuda} error={erros[`campos.${c.nome}`]}>
          <Input type={c.secreto ? "password" : "text"} autoComplete="off" autoFocus={!!conexao && i === 0} value={v[c.nome] ?? ""} onChange={(e) => setV({ ...v, [c.nome]: e.target.value })} />
        </Field>
      ))}
      {!conexao && (
        <Field label="Ambiente">
          <Select value={ambiente} onChange={(e) => setAmbiente(e.target.value)} options={[{ value: "producao", label: "Produção" }, { value: "sandbox", label: "Teste (sandbox)" }]} />
        </Field>
      )}
      <p className="int-hint">{conexao ? "Aplica-se apenas à mesma conta: para vincular outra, use «Desconectar» e conecte novamente. As novas chaves são testadas antes: se o serviço recusar, as atuais continuam válidas. Campo opcional em branco mantém o valor atual. " : ""}As chaves são armazenadas criptografadas e nunca são exibidas novamente.</p>
      <div className="int-acts">
        <Button className="primary" type="submit" carregando={salvando}>{conexao ? "Testar e alterar" : "Conectar"}</Button>
        <button type="button" className="btn" onClick={aoFechar}>Cancelar</button>
      </div>
    </form>
  );
}

function AbaAtividade({ d }: { d: Detalhe }) {
  const [page, setPage] = useState(1);
  const pag = useQuery({
    queryKey: ["integracoes", "atividade", d.id, page],
    enabled: page > 1,
    queryFn: () => api.call(api.client.GET("/integracoes/provedores/{provedor}/atividade", { params: { path: { provedor: d.id }, query: { page, per_page: 25 } } })),
  });
  const itens = page === 1 ? d.atividade : pag.data?.items ?? [];
  if (!d.atividade.length && page === 1) return <Empty title="Sem atividade ainda" text="Os envios, avisos e falhas aparecem aqui depois de conectar." />;
  return (
    <div className="int-aba">
      {page > 1 && <AvisoAtualizar q={pag} />}
      {page > 1 && estadoDaLista(pag, false) === "erro" && <ErroCarregar q={pag} oque="a atividade" />}
      <ul className="int-log">
        {itens.map((l, i) => (
          <li key={i}>
            <time>{quando(l.em)}</time>
            <div>{l.resumo}{l.ref && <small>{l.ref}</small>}</div>
            <span className={`status ${l.resultado === "ok" ? "s-ok" : l.resultado === "aviso" ? "s-wait" : "s-cancel"}`}>{l.resultado === "ok" ? "Concluído" : l.resultado === "aviso" ? "Aviso" : "Falhou"}</span>
          </li>
        ))}
      </ul>
      <div className="int-acts">
        {page > 1 && <button className="btn sm" onClick={() => setPage(page - 1)}>Mais recentes</button>}
        {d.atividade.length >= 8 && (page === 1 || (pag.data && pag.data.total > page * 25)) && <button className="btn sm" onClick={() => setPage(page + 1)}>Ver mais</button>}
      </div>
    </div>
  );
}

// ---------- Sugerir ----------
function SugerirModal({ open, onClose }: { open: boolean; onClose: () => void }) {
  const toast = useToast();
  const [f, setF] = useState({ nome: "", para_que: "", importancia: "media", email_retorno: "" });
  const [erros, setErros] = useState<Record<string, string>>({});
  const [salvando, setSalvando] = useState(false);
  async function enviar() {
    setSalvando(true);
    setErros({});
    try {
      await api.call(api.client.POST("/integracoes/sugestoes", { body: { ...f, importancia: f.importancia as "media" } }));
      toast("Sugestão enviada. Agradecemos.");
      setF({ nome: "", para_que: "", importancia: "media", email_retorno: "" });
      onClose();
    } catch (e) {
      if (e instanceof ApiError && temErrosDeCampo(e)) setErros(e.fields);
      else toast(msgErro(e, "Não foi possível enviar a sugestão."), "erro");
    } finally {
      setSalvando(false);
    }
  }
  return (
    <Modal
      open={open}
      onClose={onClose}
      title="Sugerir integração"
      footer={
        <>
          <button className="btn" onClick={onClose}>Cancelar</button>
          <Button className="primary" carregando={salvando} onClick={enviar} data-testid="int-enviar-sugestao">Enviar sugestão</Button>
        </>
      }
    >
      <p className="muted" style={{ marginTop: 0 }}>Informe o serviço que deseja integrar ao Nitrous. A sugestão é avaliada pela nossa equipe e não é enviada a terceiros.</p>
      <div className="form-grid">
        <Field label="Nome da integração" req error={erros.nome} span={4}><Input value={f.nome} maxLength={80} onChange={(e) => setF({ ...f, nome: e.target.value })} data-testid="int-sug-nome" /></Field>
        <Field label="Finalidade de uso" span={4}><textarea className="int-ta" value={f.para_que} maxLength={600} onChange={(e) => setF({ ...f, para_que: e.target.value })} /></Field>
        <Field label="Importância" span={2}>
          <Select value={f.importancia} onChange={(e) => setF({ ...f, importancia: e.target.value })} options={[{ value: "baixa", label: "Desejável" }, { value: "media", label: "Importante" }, { value: "alta", label: "Essencial" }]} />
        </Field>
        <Field label="E-mail para retorno (opcional)" error={erros.email_retorno} span={2}><Input kind="email" value={f.email_retorno} maxLength={120} onChange={(e) => setF({ ...f, email_retorno: e.target.value })} /></Field>
      </div>
    </Modal>
  );
}

// ---------- Administração do produto ----------
function SugestoesRecebidas({ open, onClose }: { open: boolean; onClose: () => void }) {
  const q = useQuery({ queryKey: ["integracoes", "sugestoes"], enabled: open, queryFn: () => api.call(api.client.GET("/integracoes/sugestoes")) });
  return (
    <Modal open={open} onClose={onClose} title="Sugestões recebidas" wide footer={<button className="btn" onClick={onClose}>Fechar</button>}>
      <AvisoAtualizar q={q} />
      <CorpoDaLista
        q={q}
        oque="as sugestões"
        vazio={!q.data?.length ? <Empty title="Nenhuma sugestão ainda" /> : null}
      >
        <ul className="int-log">
          {(q.data ?? []).map((s) => (
            <li key={s.id}>
              <time>{dataHoraBR(s.criado_em)}</time>
              <div><b>{s.nome}</b>{s.tipo === "interesse" ? " (avisar-me)" : ""}<small>{s.empresa}{s.usuario ? ` · ${s.usuario}` : ""}{s.para_que ? ` · ${s.para_que}` : ""}{s.email_retorno ? ` · ${s.email_retorno}` : ""}</small></div>
              <span className="status s-draft">{s.importancia}</span>
            </li>
          ))}
        </ul>
      </CorpoDaLista>
    </Modal>
  );
}
