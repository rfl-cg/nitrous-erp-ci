import { msgErro } from "../lib/erro";
import { RodapePaginacao } from "../ui/Paginacao";
import { acaoConflitoDeEdicao } from "../lib/versao-edicao";
import "./webhooks.css";
import { ApiError } from "@nitrous/api-client";
import { Check, Copy, Eye, PaperPlaneTilt, Plus } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useEffect, useMemo, useState } from "react";
import { api, useCan } from "../lib/session";
import { TabelaResponsiva } from "../ui/ListaCartoes";
import { IconSwap } from "../ui/IconSwap";
import { useCopiar } from "../ui/useCopiar";
import { Empty, Field, Input, Modal, Select, Spinner, Switch, Tabs, useConfirm, useToast, ThAcoes } from "../ui/ui";
import { AvisoAtualizar, ErroApoio, ErroCarregar, ErroOpcoes, erroDoDetalhe, estadoDaLista } from "../ui/ErroCarregar";
import { linhaClicavel } from "../ui/linhaClicavel";
import { CelulaAbrir, LinkLinha } from "../ui/LinkLinha";
import { Head } from "./Configuracoes";
import { fmtDataHoraSeg, hojeISO, somaDias, fmtDiaHora, haTempoNunca as haTempo } from "../lib/datas";
import { horaBR as hora, contagem } from "../lib/format";
import { useLojas } from "../lib/listas-apoio";
import { OQUE } from "../lib/nomes-apoio";
import { numeroPlano } from "../lib/numeros";
import { useReiniciarAoTrocar } from "../lib/useReiniciarAoTrocar";
import { ComMicrofone } from "../ui/Microfone";
import { usePerguntaNoCelular } from "./secoesNoCelular";

// W-03: webhooks de saída. Lista, detalhe com o histórico de entregas, cadastro com os eventos do catálogo e o segredo (mostrado uma vez).

type Webhook = {
  atualizado_em: string;
  id: string;
  nome: string;
  url: string;
  loja_id?: string | null;
  loja_nome?: string;
  versao: number;
  eventos: string[];
  ativo: boolean;
  situacao: "ativo" | "com_falhas" | "pausado" | "desligado";
  desligado_em?: string | null;
  desligado_motivo?: string;
  segredo_dica: string;
  segredo_anterior_ate?: string | null;
  falhas_seguidas: number;
  desliga_em: number;
  canceladas: number;
  ultimo_sucesso_em?: string | null;
  ultima_entrega_em?: string | null;
  entregas_7d: number;
  sucesso_7d_pct?: number | null;
  latencia_media_ms?: number | null;
};
type Entrega = {
  id: string;
  evento_id?: string | null;
  evento_tipo: string;
  estado: "pendente" | "entregue" | "falhou" | "cancelada";
  tentativas: number;
  max_tentativas: number;
  resposta_status?: number | null;
  latencia_ms?: number | null;
  resposta_trecho?: string;
  erro?: string;
  teste: boolean;
  proxima_em?: string | null;
  ultima_tentativa_em?: string | null;
  criado_em: string;
};
type Tipo = { tipo: string; agregado: string; versao: number; descricao: string };

const quando = (iso?: string | null) => {
  if (!iso) return "—";
  const d = new Date(iso);
  const hoje = new Date();
  return d.toDateString() === hoje.toDateString() ? hora(iso) : fmtDiaHora(d);
};
const tempo = (ms?: number | null) => (ms === null || ms === undefined ? "—" : ms >= 1000 ? `${numeroPlano(ms / 1000, 1)} s` : `${ms} ms`);
const resumoEventos = (e: string[]) => (e.includes("*") ? "todos" : e.length > 3 ? `${e.slice(0, 3).join(", ")} e mais ${e.length - 3}` : e.join(", "));

const SITUACAO: Record<Webhook["situacao"], { texto: string; classe: string }> = {
  ativo: { texto: "Ativo", classe: "s-ok" },
  com_falhas: { texto: "Com falhas", classe: "s-wait" },
  pausado: { texto: "Pausado", classe: "s-draft" },
  desligado: { texto: "Desativado automaticamente", classe: "s-cancel" },
};
const Situacao = ({ w }: { w: Webhook }) => <span className={`status ${SITUACAO[w.situacao].classe}`}>{SITUACAO[w.situacao].texto}</span>;

const GRUPOS: Record<string, string> = {
  orcamento: "Orçamentos", venda: "Vendas", devolucao: "Devoluções", nota: "Notas fiscais", nota_compra: "Notas de compra", compra: "Compras",
  lancamento: "Contas a pagar e a receber", pagamento: "Pagamentos", boleto: "Boletos", estoque: "Estoque", cliente: "Clientes", fornecedor: "Fornecedores",
  transportadora: "Transportadoras", produto: "Produtos", servico: "Serviços", certificado: "Certificado digital", aprovacao: "Aprovações",
};
const grupoDe = (tipo: string) => tipo.split(".")[0];

function useTipos() {
  return useQuery({ queryKey: ["webhooks-eventos"], queryFn: () => api.call(api.client.GET("/webhooks/eventos")) as Promise<Tipo[]>, staleTime: 5 * 60_000 });
}

// ---------- lista ----------

export function Webhooks() {
  const can = useCan();
  const nav = useNavigate();
  const toast = useToast();
  const qc = useQueryClient();
  const [busca, setBusca] = useState("");
  const [novo, setNovo] = useState(false);
  const [segredo, setSegredo] = useState<{ id: string; segredo: string } | null>(null);
  const consulta = useQuery({ queryKey: ["webhooks"], queryFn: () => api.call(api.client.GET("/webhooks")) as Promise<Webhook[]>, refetchInterval: 15_000 });
  const { data, isPending } = consulta;
  const lista = useMemo(() => {
    const b = busca.trim().toLowerCase();
    return (data ?? []).filter((w) => !b || w.nome.toLowerCase().includes(b) || w.url.toLowerCase().includes(b));
  }, [data, busca]);

  const envio = usePerguntaNoCelular();
  async function testar(w: Webhook) {
    if (!(await envio.perguntar("Enviar um teste?", `O Nitrous envia um evento de teste para ${w.url}.`, "Enviar teste"))) return;
    try {
      const r = await api.call(api.client.POST("/webhooks/{id}/teste", { params: { path: { id: w.id } } }));
      toast(r.entregue ? `Teste entregue (HTTP ${r.resposta_status}, ${tempo(r.latencia_ms)}).` : `O teste falhou: ${r.erro ?? "sem resposta"}`);
      await qc.invalidateQueries({ queryKey: ["webhooks"] });
    } catch (e) {
      toast(msgErro(e, "Não foi possível enviar o teste."));
    }
  }

  return (
    <div className="webhooks-pg" data-testid="webhooks">
      <Head titulo="Webhooks de saída">
        {can("config.webhooks") && (
          <button className="btn primary" onClick={() => setNovo(true)} data-testid="webhook-novo">
            <Plus size={16} /> Novo webhook
          </button>
        )}
      </Head>
      <p className="muted wh-intro">O Nitrous notifica outro sistema (contador, loja virtual, BI) sobre os eventos: cada envio é assinado e identificado para evitar duplicação no receptor, reenviado com intervalo crescente em caso de falha e registrado no histórico.</p>
      <div className="wh-busca">
        <ComMicrofone linha aoTexto={setBusca}>
          <Input className="mini" value={busca} onChange={(e) => setBusca(e.target.value)} placeholder="Buscar por nome ou URL" aria-label="Buscar webhook" />
        </ComMicrofone>
      </div>
      {isPending && <Spinner />}
      <AvisoAtualizar q={consulta} />
      {estadoDaLista(consulta, false) === "erro" && <ErroCarregar q={consulta} oque="os webhooks" />}
      {data && data.length === 0 && (
        <Empty title="Nenhum webhook ainda" text="Cadastre o endereço HTTPS que deve receber os eventos do Nitrous." action={<button className="btn primary" onClick={() => setNovo(true)}>Novo webhook</button>} />
      )}
      {data && data.length > 0 && (
        <TabelaResponsiva rotulo="Webhooks de saída" className="table-wrap reveal" colunas={[{ id: "0", label: "Nome", prioridade: 1, principal: true }, { id: "1", label: "Eventos", prioridade: 2 }, { id: "2", label: "Sucesso (7 dias)", prioridade: 2 }, { id: "3", label: "Última entrega", prioridade: 2 }, { id: "4", label: "Situação", prioridade: 1 }, { id: "5", label: "", prioridade: 1 }]}>
          <table>
            <thead>
              <tr>
                <th>Nome</th>
                <th>Eventos</th>
                <th className="r">Sucesso (7 dias)</th>
                <th>Última entrega</th>
                <th>Situação</th>
                <ThAcoes />
              </tr>
            </thead>
            <tbody>
              {lista.map((w) => (
                <tr key={w.id} {...linhaClicavel(() => nav({ to: "/configuracoes/webhooks/$id", params: { id: w.id } }), { href: `/configuracoes/webhooks/${w.id}` })} data-testid="webhook-linha" data-situacao={w.situacao}>
                  <td>
                    <b><LinkLinha href={`/configuracoes/webhooks/${w.id}`}>{w.nome}</LinkLinha></b>
                    <div className="mono wh-url">{w.url}</div>
                  </td>
                  <td className="mono wh-eventos">{resumoEventos(w.eventos)}</td>
                  <td className="r num">{w.sucesso_7d_pct === null || w.sucesso_7d_pct === undefined ? "—" : `${w.sucesso_7d_pct} %`}</td>
                  <td>{haTempo(w.ultima_entrega_em)}</td>
                  <td>
                    <Situacao w={w} />
                  </td>
                  <td className="r wh-acoes" onClick={(e) => e.stopPropagation()}>
                    <Link className="btn sm" to="/configuracoes/webhooks/$id" params={{ id: w.id }} aria-label={`Abrir ${w.nome}`}>
                      <Eye size={14} /> Abrir
                    </Link>
                    <button className="btn sm" onClick={() => testar(w)} data-testid="webhook-testar" aria-label={`Enviar teste para ${w.nome}`}>
                      <PaperPlaneTilt size={14} /> Enviar teste
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </TabelaResponsiva>
      )}
      <FormWebhook
        aberto={novo}
        onClose={() => setNovo(false)}
        onSalvo={(id, seg) => {
          setNovo(false);
          if (seg) setSegredo({ id, segredo: seg });
          qc.invalidateQueries({ queryKey: ["webhooks"] });
        }}
      />
      {envio.node}
      <SegredoModal dados={segredo} onClose={() => { const id = segredo?.id; setSegredo(null); if (id) nav({ to: "/configuracoes/webhooks/$id", params: { id } }); }} />
    </div>
  );
}

// ---------- cadastro e edição ----------

function FormWebhook({ aberto, webhook, onClose, onSalvo }: { aberto: boolean; webhook?: Webhook; onClose: () => void; onSalvo: (id: string, segredo?: string) => void }) {
  const lojas = useLojas();
  const tipos = useTipos();
  const toast = useToast();
  const [f, setF] = useState({ nome: "", url: "", loja_id: "", versao: "1" });
  const [sel, setSel] = useState<Set<string>>(new Set());
  const [filtro, setFiltro] = useState("");
  const [erro, setErro] = useState<{ campo: string; texto: string } | null>(null);
  const [salvando, setSalvando] = useState(false);
  useEffect(() => {
    if (!aberto) return;
    setF({ nome: webhook?.nome ?? "", url: webhook?.url ?? "", loja_id: webhook?.loja_id ?? "", versao: String(webhook?.versao ?? 1) });
    setSel(new Set(webhook?.eventos ?? []));
    setFiltro("");
    setErro(null);
  }, [aberto, webhook]);

  const porGrupo = useMemo(() => {
    const m = new Map<string, Tipo[]>();
    for (const t of tipos.data ?? []) m.set(grupoDe(t.tipo), [...(m.get(grupoDe(t.tipo)) ?? []), t]);
    return [...m.entries()];
  }, [tipos.data]);
  const ligado = (tipo: string) => sel.has("*") || sel.has(`${grupoDe(tipo)}.*`) || sel.has(tipo);
  const todosTipos = (tipos.data ?? []).map((t) => t.tipo);

  // Desmarcar um tipo de um grupo (ou de «todos») abre o curinga nos tipos que continuam marcados.
  function alternarTipo(tipo: string) {
    const s = new Set(sel);
    if (ligado(tipo)) {
      const era = new Set(todosTipos.filter(ligado));
      s.delete("*");
      s.delete(`${grupoDe(tipo)}.*`);
      s.delete(tipo);
      // vira lista de tipos exatos (menos este) e volta a juntar os grupos inteiros
      for (const t of era) if (t !== tipo) s.add(t);
      for (const [g, ts] of porGrupo) if (ts.every((t) => s.has(t.tipo))) { ts.forEach((t) => s.delete(t.tipo)); s.add(`${g}.*`); }
    } else s.add(tipo);
    setSel(s);
  }
  function alternarGrupo(g: string, ts: Tipo[]) {
    const s = new Set(sel);
    const todos = ts.every((t) => ligado(t.tipo));
    if (todos) {
      const era = new Set(todosTipos.filter(ligado));
      s.delete("*");
      s.delete(`${g}.*`);
      for (const t of ts) { s.delete(t.tipo); era.delete(t.tipo); }
      for (const t of era) s.add(t);
      for (const [g2, ts2] of porGrupo) if (ts2.every((t) => s.has(t.tipo))) { ts2.forEach((t) => s.delete(t.tipo)); s.add(`${g2}.*`); }
    } else {
      ts.forEach((t) => s.delete(t.tipo));
      s.add(`${g}.*`);
    }
    setSel(s);
  }
  const todosLigados = todosTipos.length > 0 && todosTipos.every(ligado);

  async function salvar() {
    setErro(null);
    if (!f.nome.trim()) return setErro({ campo: "nome", texto: "Informe o nome." });
    if (!f.url.trim()) return setErro({ campo: "url", texto: "Informe o endereço." });
    if (sel.size === 0) return setErro({ campo: "eventos", texto: "Selecione pelo menos um evento." });
    setSalvando(true);
    try {
      const body = { nome: f.nome.trim(), url: f.url.trim(), loja_id: f.loja_id || undefined, versao: Number(f.versao) || 1, eventos: todosLigados ? ["*"] : [...sel] };
      if (webhook) {
        await api.call(api.client.PUT("/webhooks/{id}", { params: { path: { id: webhook.id }, query: { versao: webhook.atualizado_em } }, body }));
        onSalvo(webhook.id);
      } else {
        const r = await api.call(api.client.POST("/webhooks", { body }));
        onSalvo(r.webhook.id, r.segredo);
      }
    } catch (e) {
      if (e instanceof ApiError) {
        const acao = acaoConflitoDeEdicao(e);
        if (acao) { toast(e.message, "erro", acao); return; }
        const [campo, texto] = Object.entries(e.fields)[0] ?? ["", e.message];
        setErro({ campo, texto });
      } else setErro({ campo: "", texto: "Não foi possível salvar." });
    } finally {
      setSalvando(false);
    }
  }

  const b = filtro.trim().toLowerCase();
  return (
    <Modal
      open={aberto}
      onClose={onClose}
      wide
      title={webhook ? "Editar webhook" : "Novo webhook"}
      footer={
        <>
          <button className="btn ghost" onClick={onClose}>Cancelar</button>
          <button className="btn primary" onClick={salvar} disabled={salvando} data-testid="webhook-salvar">
            {webhook ? "Salvar" : "Salvar e gerar segredo"}
          </button>
        </>
      }
    >
      <div className="wh-form" data-testid="webhook-form">
        <div className="wh-nota">O destino precisa ser <b>HTTPS</b> e público. Endereços internos (rede privada, localhost, metadados de nuvem) são bloqueados a cada tentativa, e redirecionamentos não são seguidos.</div>
        {erro && !["nome", "url", "eventos", "loja_id", "versao"].includes(erro.campo) && <div className="wh-erro" role="alert">{erro.texto}</div>}
        <div className="wh-grid2">
          <Field label="Nome" req error={erro?.campo === "nome" ? erro.texto : undefined}>
            <Input value={f.nome} maxLength={120} onChange={(e) => setF({ ...f, nome: e.target.value })} placeholder="ERP → Contabilidade" aria-label="Nome do webhook" data-testid="webhook-nome" />
          </Field>
          <Field label="URL de destino" req error={erro?.campo === "url" ? erro.texto : undefined}>
            <Input className="mono" value={f.url} onChange={(e) => setF({ ...f, url: e.target.value })} placeholder="https://api.exemplo.com/hooks/nitrous" inputMode="url" autoCapitalize="off" autoCorrect="off" spellCheck={false} aria-label="URL de destino" data-testid="webhook-url" />
          </Field>
        </div>
        <ErroApoio consultas={[[lojas, OQUE.lojas]]} />
        <div className="wh-grid2">
          <Field label="Loja" hint="Ou apenas eventos de uma loja." error={erro?.campo === "loja_id" ? erro.texto : undefined}>
            <Select value={f.loja_id} onChange={(e) => setF({ ...f, loja_id: e.target.value })} options={[{ value: "", label: "Todas as lojas" }, ...(lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))]} aria-label="Loja" />
          </Field>
          <Field label="Versão do formato" error={erro?.campo === "versao" ? erro.texto : undefined}>
            <Select value={f.versao} onChange={(e) => setF({ ...f, versao: e.target.value })} options={[{ value: "1", label: "v1 (atual)" }]} aria-label="Versão do formato" />
          </Field>
        </div>
        <div className="wh-eventos-form" data-testid="webhook-eventos">
          <div className="wh-lb">Eventos <b className="wh-rq">*</b></div>
          <ComMicrofone linha aoTexto={setFiltro}>
            <Input className="mini" value={filtro} onChange={(e) => setFiltro(e.target.value)} placeholder="Filtrar tipos de evento" aria-label="Filtrar tipos de evento" />
          </ComMicrofone>
          {tipos.isPending && <Spinner />}
          <ErroOpcoes q={tipos} oque={OQUE.tiposEvento} />
          <label className="ck wh-ck">
            <input type="checkbox" checked={todosLigados} onChange={() => setSel(todosLigados ? new Set() : new Set(["*"]))} data-testid="evento-todos" />
            <span>Todos os eventos</span>
          </label>
          {erro?.campo === "eventos" && <small className="err">{erro.texto}</small>}
          {porGrupo.map(([g, ts]) => {
            const visiveis = ts.filter((t) => !b || t.tipo.includes(b) || t.descricao.toLowerCase().includes(b));
            if (!visiveis.length) return null;
            return (
              <div className="wh-grupo" key={g}>
                <div className="wh-grupo-topo">
                  <label className="ck wh-ck">
                    <input type="checkbox" checked={ts.every((t) => ligado(t.tipo))} onChange={() => alternarGrupo(g, ts)} aria-label={`${GRUPOS[g] ?? g} (todos)`} data-testid={`grupo-${g}`} />
                    <span>{GRUPOS[g] ?? g} (todos)</span>
                  </label>
                  <span className="muted">{contagem(ts.length, "tipo", "tipos")}</span>
                </div>
                <div className="wh-grupo-lista">
                  {visiveis.map((t) => (
                    <label className="ck wh-ck" key={t.tipo} title={t.descricao}>
                      <input type="checkbox" checked={ligado(t.tipo)} onChange={() => alternarTipo(t.tipo)} data-testid={`evento-${t.tipo}`} />
                      <span className="mono">{t.tipo}</span>
                    </label>
                  ))}
                </div>
              </div>
            );
          })}
        </div>
      </div>
    </Modal>
  );
}

function SegredoModal({ dados, onClose }: { dados: { id: string; segredo: string } | null; onClose: () => void }) {
  const [copiar, copiado] = useCopiar();
  return (
    <Modal open={!!dados} onClose={onClose} title="Segredo do webhook" footer={<button className="btn primary" onClick={onClose} data-testid="segredo-copiei">Copiado</button>}>
      <div className="wh-form">
        <div className="wh-nota wh-aviso"><b>Copie agora.</b> O segredo é exibido apenas uma vez e fica armazenado no cofre. Depois, só é possível gerar um novo.</div>
        <div className="wh-segredo">
          <span className="mono" data-testid="webhook-segredo">{dados?.segredo}</span>
          <button className="btn sm" onClick={() => dados && copiar(dados.segredo, { falha: "Não foi possível copiar; selecione o texto e copie.", erro: false })}>
            <IconSwap on={copiado} a={<Copy size={14} />} b={<Check size={14} />} /> Copiar
          </button>
        </div>
        <p className="muted wh-pequeno">Ao <b>girar</b> o segredo, o anterior permanece válido por 24 horas para a alteração no receptor, sem perda de entregas.</p>
      </div>
    </Modal>
  );
}

// ---------- detalhe ----------

type Aba = "entregas" | "config" | "segredo";
const PERIODOS = [
  { value: "hoje", label: "Hoje" },
  { value: "7", label: "Últimos 7 dias" },
  { value: "30", label: "Últimos 30 dias" },
  { value: "todos", label: "Todo o período" },
];
const diasAtrasISO = (diasAtras: number) => somaDias(hojeISO(null), -diasAtras);

export function WebhookDetalhe({ id }: { id: string }) {
  const toast = useToast();
  const qc = useQueryClient();
  const can = useCan();
  const { confirm, node } = useConfirm();
  const nav = useNavigate();
  const [aba, setAba] = useState<Aba>("entregas");
  const [editar, setEditar] = useState<Webhook>();
  const [segredo, setSegredo] = useState<{ id: string; segredo: string } | null>(null);
  const webhook = useQuery({ queryKey: ["webhook", id], queryFn: () => api.call(api.client.GET("/webhooks/{id}", { params: { path: { id } } })) as Promise<Webhook>, refetchInterval: 8_000 });
  const { data: w, isPending } = webhook;
  const pode = can("config.webhooks");

  const recarregar = async () => {
    await qc.invalidateQueries({ queryKey: ["webhook", id] });
    await qc.invalidateQueries({ queryKey: ["webhook-entregas", id] });
    await qc.invalidateQueries({ queryKey: ["webhooks"] });
  };
  async function acao(fn: () => Promise<unknown>, ok: string) {
    try {
      await fn();
      await recarregar();
      toast(ok);
    } catch (e) {
      toast(msgErro(e, "Não foi possível concluir."));
    }
  }
  const testar = () =>
    acao(async () => {
      const r = await api.call(api.client.POST("/webhooks/{id}/teste", { params: { path: { id } } }));
      toast(r.entregue ? `Teste entregue (HTTP ${r.resposta_status}, ${tempo(r.latencia_ms)}).` : `O teste falhou: ${r.erro ?? "sem resposta"}`);
    }, "Teste enviado.");
  const envio = usePerguntaNoCelular();
  const pedirTeste = async () => {
    if (await envio.perguntar("Enviar um teste?", `O Nitrous envia um evento de teste para ${w?.url ?? "o destino"}.`, "Enviar teste")) await testar();
  };
  const alternarAtivo = () => (w?.ativo ? acao(() => api.call(api.client.POST("/webhooks/{id}/pausar", { params: { path: { id } } })), "Webhook pausado.") : acao(() => api.call(api.client.POST("/webhooks/{id}/religar", { params: { path: { id } } })), "Webhook reativado."));
  async function reenviarCanceladas(n: number) {
    if (!(await confirm("Reenviar as entregas canceladas?", `${contagem(n, "entrega volta", "entregas voltam")} à fila e ${n === 1 ? "é enviada" : "são enviadas"} efetivamente ao destino, com o mesmo id de evento.`, "Reenviar"))) return;
    try {
      const r = await api.call(api.client.POST("/webhooks/{id}/reenviar-canceladas", { params: { path: { id } } }));
      await qc.invalidateQueries({ queryKey: ["webhook-entregas", id] });
      await recarregar();
      toast(r.reenviadas > 0 ? `${contagem(r.reenviadas, "entrega na fila", "entregas na fila")} para reenvio.` : "Nenhum item a reenviar no momento; tente novamente em instantes.");
    } catch (e) {
      toast(msgErro(e, "Não foi possível reenviar."));
    }
  }
  async function girar() {
    if (!(await confirm("Gerar um novo segredo?", "Será gerado um novo segredo. O anterior continua assinando por 24 horas, para a alteração no receptor.", "Gerar novo segredo"))) return;
    try {
      const r = await api.call(api.client.POST("/webhooks/{id}/segredo", { params: { path: { id } } }));
      setSegredo({ id, segredo: r.segredo });
      await recarregar();
    } catch (e) {
      toast(msgErro(e, "Não foi possível gerar um novo segredo."));
    }
  }
  async function excluir() {
    if (!(await confirm("Excluir o webhook?", "O cadastro e o histórico de entregas são excluídos. Esta ação não pode ser desfeita.", "Excluir", true))) return;
    try {
      await api.call(api.client.DELETE("/webhooks/{id}", { params: { path: { id } } }));
      await qc.invalidateQueries({ queryKey: ["webhooks"] });
      toast("Webhook excluído.");
      nav({ to: "/configuracoes/webhooks" });
    } catch (e) {
      toast(msgErro(e, "Não foi possível excluir."));
    }
  }

  return (
    <div className="webhooks-pg" data-testid="webhook-detalhe">
      <Head titulo={w?.nome ?? "Webhook"}>
        {w && pode && (
          <>
            <button className="btn" onClick={pedirTeste} data-testid="detalhe-testar"><PaperPlaneTilt size={16} /> Enviar teste</button>
            <button className="btn" onClick={alternarAtivo} data-testid="detalhe-ativo">{w.ativo ? "Pausar" : "Reativar"}</button>
            <button className="btn primary" onClick={() => setEditar(w)} data-testid="detalhe-editar">Editar</button>
          </>
        )}
      </Head>
      <Link className="wh-voltar" to="/configuracoes/webhooks">← Todos os webhooks</Link>
      {isPending && <Spinner />}
      <AvisoAtualizar q={webhook} />
      {/* o 404 segue com a mensagem de antes; outra falha sem dado oferece tentar de novo (TD-ERRO-LISTAS-c) */}
      {erroDoDetalhe(webhook) ? <ErroCarregar q={webhook} oque="o webhook" /> : webhook.isError && !w && <div className="wh-erro" role="alert">Não foi possível carregar o webhook.</div>}
      {w && (
        <>
          <div className="wh-resumo">
            <Situacao w={w} />
            <span className="mono wh-url">{w.url}</span>
          </div>
          {w.situacao === "desligado" && (
            <div className="wh-nota wh-aviso" role="alert" data-testid="webhook-desligado">
              <b>Desativado automaticamente</b> em {w.desligado_em ? fmtDataHoraSeg(w.desligado_em) : "—"}: {w.desligado_motivo} Corrija o receptor e use «Reativar»; depois use «Reenviar canceladas». As que falharam são reenviadas pelo histórico.
            </div>
          )}
          {pode && w.ativo && w.canceladas > 0 && (
            <div className="wh-nota wh-canceladas" data-testid="webhook-canceladas">
              <span>{contagem(w.canceladas, "entrega foi cancelada", "entregas foram canceladas")} enquanto o webhook esteve pausado ou desativado.</span>
              <button className="btn" onClick={() => reenviarCanceladas(w.canceladas)} data-testid="reenviar-canceladas">
                <PaperPlaneTilt size={16} /> Reenviar canceladas
              </button>
            </div>
          )}
          <Tabs<Aba> items={[{ value: "entregas", label: "Entregas" }, { value: "config", label: "Configuração" }, { value: "segredo", label: "Segredo" }]} value={aba} onChange={setAba} />
          {aba === "entregas" && <Entregas id={id} w={w} podeReenviar={pode} onMudou={recarregar} />}
          {aba === "config" && (
            <div className="wh-card" data-testid="webhook-config">
              <dl className="wh-kv">
                <dt>Nome</dt><dd>{w.nome}</dd>
                <dt>URL de destino</dt><dd className="mono">{w.url}</dd>
                <dt>Loja</dt><dd>{w.loja_nome || "Todas as lojas"}</dd>
                <dt>Versão do formato</dt><dd>v{w.versao}</dd>
                <dt>Eventos</dt><dd className="mono">{w.eventos.join(", ")}</dd>
                <dt>Situação</dt><dd><Situacao w={w} /></dd>
              </dl>
              {pode && (
                <div className="wh-linha-acoes">
                  <label className="wh-ativo"><span>Ativo</span><Switch checked={w.ativo} onChange={alternarAtivo} label="Webhook ativo" /></label>
                  <button className="btn danger" onClick={excluir} data-testid="detalhe-excluir">Excluir webhook</button>
                </div>
              )}
            </div>
          )}
          {aba === "segredo" && (
            <div className="wh-card" data-testid="webhook-segredo-aba">
              <p className="muted wh-pequeno">O segredo assina cada envio. Ele é exibido apenas na criação ou na geração de um novo; aqui aparece só o final.</p>
              <dl className="wh-kv">
                <dt>Segredo atual</dt><dd className="mono">whsec_…{w.segredo_dica}</dd>
                {w.segredo_anterior_ate && (<><dt>Segredo anterior</dt><dd>válido até {fmtDataHoraSeg(w.segredo_anterior_ate)}</dd></>)}
              </dl>
              {pode && <button className="btn" onClick={girar} data-testid="segredo-girar">Gerar novo segredo</button>}
              <Assinatura />
            </div>
          )}
          <FormWebhook aberto={!!editar} webhook={editar} onClose={() => setEditar(undefined)} onSalvo={() => { setEditar(undefined); recarregar(); toast("Webhook salvo."); }} />
        </>
      )}
      <SegredoModal dados={segredo} onClose={() => setSegredo(null)} />
      {node}
      {envio.node}
    </div>
  );
}

function Assinatura() {
  return (
    <details className="wh-assina">
      <summary>Verificação da assinatura pelo receptor (HMAC-SHA256)</summary>
      <pre className="mono">{`Nitrous-Signature: t=1763491200,v1=5f2b…9c1e
Nitrous-Event-Id: 01a1d078-c633-7263-a1d6-48e56874f9e2
Nitrous-Event-Type: nota.autorizada
Nitrous-Delivery-Attempt: 1

v1 = HMAC_SHA256(segredo, t + "." + corpo)
Recuse se t tiver mais de 5 minutos. Deduplique pelo Event-Id.
Durante as 24 horas após a geração de um novo segredo, são enviados dois v1: aceite se qualquer um conferir.`}</pre>
    </details>
  );
}

// ---------- histórico de entregas ----------

function Entregas({ id, w, podeReenviar, onMudou }: { id: string; w: Webhook; podeReenviar: boolean; onMudou: () => Promise<void> }) {
  const tipos = useTipos();
  const [falhas, setFalhas] = useState(false);
  const [tipo, setTipo] = useState("");
  const [periodo, setPeriodo] = useState("7");
  const [pagina, setPagina] = useState(1);
  const [aberta, setAberta] = useState<string | null>(null);
  useReiniciarAoTrocar([falhas, tipo, periodo], () => { setPagina(1); });
  const de = periodo === "hoje" ? diasAtrasISO(0) : periodo === "7" ? diasAtrasISO(7) : periodo === "30" ? diasAtrasISO(30) : undefined;
  const q = useQuery({
    queryKey: ["webhook-entregas", id, falhas, tipo, de, pagina],
    queryFn: () => api.call(api.client.GET("/webhooks/{id}/entregas", { params: { path: { id }, query: { apenas_falhas: falhas || undefined, tipo: tipo || undefined, de, page: pagina, per_page: 20 } } })),
    refetchInterval: 5_000,
  });
  const itens = (q.data?.items ?? []) as Entrega[];
  const paginas = Math.max(1, Math.ceil((q.data?.total ?? 0) / 20));
  const grupos = [...new Set((tipos.data ?? []).map((t) => grupoDe(t.tipo)))];

  return (
    <div data-testid="webhook-entregas">
      <div className="wh-stats">
        <div className="wh-stat"><span>Entregas (7 dias)</span><b className="num">{w.entregas_7d}</b></div>
        <div className="wh-stat"><span>Sucesso</span><b className="num">{w.sucesso_7d_pct === null || w.sucesso_7d_pct === undefined ? "—" : `${w.sucesso_7d_pct} %`}</b></div>
        <div className="wh-stat"><span>Tempo médio</span><b className="num">{tempo(w.latencia_media_ms)}</b></div>
        <div className="wh-stat"><span>Falhas consecutivas</span><b className="num">{w.falhas_seguidas}</b><small>desativa em {w.desliga_em}</small></div>
      </div>
      <div className="wh-filtros">
        <label className="ck wh-ck"><input type="checkbox" checked={falhas} onChange={(e) => setFalhas(e.target.checked)} data-testid="filtro-falhas" /><span>Somente falhas</span></label>
        <Select value={tipo} onChange={(e) => setTipo(e.target.value)} options={[{ value: "", label: "Todos os eventos" }, { value: "webhook.teste", label: "Testes" }, ...grupos.map((g) => ({ value: g, label: `${GRUPOS[g] ?? g} (${g}.*)` }))]} aria-label="Evento" className="mini" />
        <Select value={periodo} onChange={(e) => setPeriodo(e.target.value)} options={PERIODOS} aria-label="Período" className="mini" />
      </div>
      {q.isPending && <Spinner />}
      <ErroApoio consultas={[[tipos, OQUE.tiposEvento]]} />
      <AvisoAtualizar q={q} />
      {estadoDaLista(q, false) === "erro" && <ErroCarregar q={q} oque="as entregas" />}
      {q.data && itens.length === 0 && <Empty title="Nenhuma entrega neste filtro" text={falhas ? "Nenhuma falha registrada." : "Os eventos assinados por este webhook aparecem aqui quando ocorrem. Use «Enviar teste» para verificar se o destino responde."} />}
      {itens.length > 0 && (
        <TabelaResponsiva rotulo="Entregas do webhook" className="table-wrap reveal" colunas={[{ id: "0", label: "Evento", prioridade: 1, principal: true }, { id: "1", label: "Tentativa", prioridade: 2 }, { id: "2", label: "Resposta", prioridade: 1 }, { id: "3", label: "Tempo", prioridade: 2 }, { id: "4", label: "Data e hora", prioridade: 1 }, { id: "5", label: "Situação", prioridade: 1 }, { id: "6", label: "", prioridade: 1 }]}>
          <table>
            <thead>
              <tr>
                <th>Evento</th>
                <th>Tentativa</th>
                <th>Resposta</th>
                <th className="r">Tempo</th>
                <th>Data e hora</th>
                <th>Situação</th>
                <ThAcoes />
              </tr>
            </thead>
            <tbody>
              {itens.map((e) => (
                <tr key={e.id} {...linhaClicavel(() => setAberta(e.id))} data-testid="entrega-linha" data-estado={e.estado}>
                  <td className="mono"><CelulaAbrir aoAbrir={() => setAberta(e.id)}>{e.evento_tipo}</CelulaAbrir></td>
                  <td>{e.tentativas > 1 || e.estado !== "entregue" ? `${e.tentativas} de ${e.max_tentativas}` : e.tentativas}</td>
                  <td>{e.resposta_status ? <span className={`wh-http h${Math.floor(e.resposta_status / 100)}`}>{e.resposta_status}</span> : <span className="muted">{e.erro ? "sem resposta" : "—"}</span>}</td>
                  <td className="r num">{tempo(e.latencia_ms)}</td>
                  <td>{quando(e.ultima_tentativa_em ?? e.criado_em)}</td>
                  <td>
                    {e.estado === "entregue" && <span className="status s-ok">Entregue</span>}
                    {e.estado === "pendente" && <span className="status s-wait">{e.proxima_em ? `Nova tentativa ${hora(e.proxima_em)}` : "Na fila"}</span>}
                    {e.estado === "falhou" && <span className="status s-cancel">Falhou</span>}
                    {e.estado === "cancelada" && <span className="status s-draft">Cancelada</span>}
                  </td>
                  <td className="r" onClick={(ev) => ev.stopPropagation()}>
                    <button className="btn sm" onClick={() => setAberta(e.id)} aria-label={`Ver entrega de ${e.evento_tipo}`}><Eye size={14} /> Ver</button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </TabelaResponsiva>
      )}
      <RodapePaginacao pagina={pagina} total={q.data?.total ?? 0} tamanho={20} paginar={setPagina} texto={<>Página {pagina} de {paginas}</>} botaoClasse="btn sm" esconder="tudo" />
      <EntregaModal webhookId={id} id={aberta} podeReenviar={podeReenviar && w.ativo} onClose={() => setAberta(null)} onMudou={onMudou} />
    </div>
  );
}

function EntregaModal({ webhookId, id, podeReenviar, onClose, onMudou }: { webhookId: string; id: string | null; podeReenviar: boolean; onClose: () => void; onMudou: () => Promise<void> }) {
  const toast = useToast();
  const entrega = useQuery({
    queryKey: ["webhook-entrega", webhookId, id],
    enabled: !!id,
    queryFn: () => api.call(api.client.GET("/webhooks/{id}/entregas/{entrega_id}", { params: { path: { id: webhookId, entrega_id: id! } } })),
  });
  const { data } = entrega;
  const [enviando, setEnviando] = useState(false);
  const corpo = useMemo(() => {
    if (!data?.corpo) return "";
    try {
      return JSON.stringify(JSON.parse(data.corpo), null, 2);
    } catch {
      return data.corpo;
    }
  }, [data?.corpo]);
  const envio = usePerguntaNoCelular();
  async function reenviar() {
    if (!id) return;
    if (!(await envio.perguntar("Reenviar a entrega?", "O mesmo corpo é enviado novamente ao destino.", "Reenviar entrega"))) return;
    setEnviando(true);
    try {
      await api.call(api.client.POST("/webhooks/{id}/entregas/{entrega_id}/reenviar", { params: { path: { id: webhookId, entrega_id: id } } }));
      toast("Entrega na fila para reenvio.");
      await onMudou();
      onClose();
    } catch (e) {
      toast(msgErro(e, "Não foi possível reenviar."));
    } finally {
      setEnviando(false);
    }
  }
  const e = data as (Entrega & { destino: string; corpo: string }) | undefined;
  return (
    <Modal
      open={!!id}
      onClose={onClose}
      wide
      title={e ? `Entrega de ${e.evento_tipo}` : "Entrega"}
      footer={
        <>
          <button className="btn ghost" onClick={onClose}>Fechar</button>
          {e && !e.teste && podeReenviar && (
            <button className="btn primary" onClick={reenviar} disabled={enviando} data-testid="entrega-reenviar">
              <PaperPlaneTilt size={16} /> Reenviar agora
            </button>
          )}
        </>
      }
    >
      {!e && estadoDaLista(entrega, false) === "erro" ? (
        <ErroCarregar q={entrega} oque="a entrega" />
      ) : !e ? (
        <Spinner />
      ) : (
        <div className="wh-form" data-testid="entrega-detalhe">
          {e.estado === "falhou" && <div className="wh-nota wh-erro-nota"><b>Falhou</b> após {contagem(e.tentativas, "tentativa", "tentativas")}{e.ultima_tentativa_em ? ` (a última às ${hora(e.ultima_tentativa_em)})` : ""}.</div>}
          {e.estado === "pendente" && <div className="wh-nota wh-aviso">Em nova tentativa: {e.tentativas} de {e.max_tentativas}{e.proxima_em ? `; a próxima às ${hora(e.proxima_em)}` : ""}.</div>}
          {e.estado === "cancelada" && <div className="wh-nota">Cancelada: {e.erro || "o webhook foi pausado ou desativado"}. Reative o webhook e use «Reenviar agora».</div>}
          <dl className="wh-kv">
            {e.evento_id && (<><dt>Evento</dt><dd className="mono">{e.evento_id}</dd></>)}
            <dt>Destino</dt><dd className="mono">{e.destino}</dd>
            <dt>Resposta</dt><dd>{e.resposta_status ? `HTTP ${e.resposta_status}` : e.erro || "sem resposta"}</dd>
            {e.erro && e.resposta_status ? (<><dt>Erro</dt><dd>{e.erro}</dd></>) : null}
            <dt>Tempo</dt><dd>{tempo(e.latencia_ms)}</dd>
            {e.resposta_trecho ? (<><dt>Trecho da resposta</dt><dd className="mono wh-trecho">{e.resposta_trecho}</dd></>) : null}
            {e.estado === "falhou" && (<><dt>Próxima ação</dt><dd>Nenhuma automática. Use «Reenviar agora».</dd></>)}
          </dl>
          <div>
            <div className="wh-lb">Corpo enviado</div>
            {envio.node}
            <pre className="mono wh-corpo">{corpo}</pre>
          </div>
        </div>
      )}
    </Modal>
  );
}
