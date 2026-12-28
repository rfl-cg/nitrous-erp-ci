import type { Schemas } from "@nitrous/api-client";
import { useAcaoUnica } from "../ui/useAcaoUnica";
import { msgErro } from "../lib/erro";
import "./seguranca.css";
import { DeviceMobile, Laptop, ShieldCheck } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate, useSearch } from "@tanstack/react-router";
import { lazy, Suspense, useEffect, useState } from "react";
import { api, session, useCan } from "../lib/session";
import { TabelaResponsiva } from "../ui/ListaCartoes";
import { Empty, Field, InputInteiro, Select, Spinner, Switch, Tabs, useConfirm, useToast } from "../ui/ui";
import { ErroCarregar, ErroOpcoes } from "../ui/ErroCarregar";
import { Head } from "./Configuracoes";
import { ExportacaoEmpresa } from "./ExportacaoEmpresa";
import { fmtDataHoraAno2 } from "../lib/datas";
import { BotoesPagina } from "../ui/Paginacao";

// S-09: alertas de segurança. A lista mostra o que aconteceu (90 dias); a configuração escolhe quais alertas a empresa recebe e quem os recebe.

type Sev = "alta" | "media" | "baixa";
type Alerta = { id: string; tipo: string; severidade: Sev; titulo: string; texto: string; ip?: string; ator?: string; destinatarios: number; ocorrido_em: string };
type TipoCfg = { chave: string; nome: string; descricao: string; grupo: string; severidade: Sev; ativo: boolean };
type Admin = { id: string; nome: string; email: string };
type Cfg = { tipos: TipoCfg[]; sino: boolean; email: boolean; destinatarios: string[]; administradores: Admin[]; dias_guarda: number };

const SEV: Record<Sev, { texto: string; classe: string }> = { alta: { texto: "Alta", classe: "s-cancel" }, media: { texto: "Média", classe: "s-wait" }, baixa: { texto: "Baixa", classe: "s-draft" } };
const quando = (iso: string) => fmtDataHoraAno2(iso);

const RegrasSessao = lazy(() => import("./SessoesAparelhos").then((m) => ({ default: m.RegrasSessao })));

const TrilhaAuditoria = lazy(() => import("./TrilhaAcesso").then((m) => ({ default: m.TrilhaAuditoria })));
const MeuHistoricoAcesso = lazy(() => import("./TrilhaAcesso").then((m) => ({ default: m.MeuHistoricoAcesso })));

const MeuAcesso = lazy(() => import("./AcessoCapacidades").then((m) => ({ default: m.MeuAcesso })));

const EmergenciasAuditoria = lazy(() => import("./Emergencia").then((m) => ({ default: m.EmergenciasAuditoria })));
const EmergenciaCartao = lazy(() => import("./Emergencia").then((m) => ({ default: m.EmergenciaCartao })));

type Aba = "alertas" | "configuracao" | "sessoes" | "regras" | "exportar" | "trilha" | "emergencia";

export function Seguranca() {
  const nav = useNavigate();
  const { aba: abaUrl } = useSearch({ strict: false }) as { aba?: Aba };
  const can = useCan();
  // Quem não tem permissão de segurança vê só as próprias sessões (nenhuma aba que responda 403)
  const admin = can("config.seguranca|config.grupos");
  const exporta = can("*"); // exportar os dados da empresa é só de administrador (EXP-01)
  const regras = can("config.grupos");
  const auditor = can("config.seguranca"); // PERM-27: a trilha da empresa é de quem audita
  const aba: Aba = !admin || abaUrl === "sessoes" ? "sessoes" : abaUrl === "trilha" && auditor ? "trilha" : abaUrl === "emergencia" && auditor ? "emergencia" : abaUrl === "regras" && regras ? "regras" : abaUrl === "configuracao" ? "configuracao" : abaUrl === "exportar" && exporta ? "exportar" : "alertas";
  if (!admin) {
    return (
      <div className="seguranca" data-testid="seguranca">
        <Head titulo="Aparelhos e sessões" />
        <Sessoes />
      </div>
    );
  }
  return (
    <div className="seguranca" data-testid="seguranca">
      <Head titulo="Segurança" />
      <p className="muted seg-intro">
        O administrador da empresa é avisado em tentativas de invasão ou alterações sensíveis: senha incorreta repetida, acesso de administrador em aparelho novo, alteração de permissões, verificação em duas etapas desativada, chave de API criada e varredura de rotas. O endereço de IP é exibido apenas parcialmente, e os alertas nunca contêm senha ou código.
      </p>
      <Tabs
        className="seg-abas"
        value={aba}
        onChange={(v) => nav({ to: "/configuracoes/seguranca", search: (v === "alertas" ? {} : { aba: v }) as never })}
        items={[
          { value: "alertas", label: "Alertas" },
          { value: "configuracao", label: "Destinatários e tipos de alerta" },
          { value: "sessoes", label: "Aparelhos e sessões" },
          ...(auditor ? [{ value: "trilha" as const, label: "Trilha de acesso" }, { value: "emergencia" as const, label: "Emergências" }] : []),
          ...(regras ? [{ value: "regras" as const, label: "Regras de sessão" }] : []),
          ...(exporta ? [{ value: "exportar" as const, label: "Exportar dados" }] : []),
        ]}
      />
      {aba === "regras" ? <Suspense fallback={<Spinner />}><RegrasSessao /></Suspense> : aba === "trilha" ? <Suspense fallback={<Spinner />}><TrilhaAuditoria /></Suspense> : aba === "emergencia" ? <Suspense fallback={<Spinner />}><EmergenciasAuditoria /></Suspense> : aba === "alertas" ? <Lista /> : aba === "sessoes" ? <Sessoes /> : aba === "exportar" ? <ExportacaoEmpresa /> : <Configuracao />}
    </div>
  );
}

function Lista() {
  const [tipo, setTipo] = useState("");
  const [sev, setSev] = useState("");
  const [pagina, setPagina] = useState(1);
  const cfg = useQuery({ queryKey: ["seguranca-config"], queryFn: () => api.call(api.client.GET("/config/seguranca")) as Promise<Cfg> });
  const q = useQuery({
    queryKey: ["seguranca-alertas", tipo, sev, pagina],
    queryFn: () =>
      api.call(api.client.GET("/seguranca/alertas", { params: { query: { tipo: tipo || undefined, severidade: (sev || undefined) as Sev | undefined, page: pagina, per_page: 25 } } })) as Promise<{ items: Alerta[]; total: number; per_page: number }>,
  });
  const paginas = q.data ? Math.max(1, Math.ceil(q.data.total / q.data.per_page)) : 1;
  return (
    <>
      <div className="seg-filtros">
        <Select
          className="mini"
          value={tipo}
          onChange={(e) => {
            setTipo(e.target.value);
            setPagina(1);
          }}
          placeholder="Tipo: todos"
          options={(cfg.data?.tipos ?? []).map((t) => ({ value: t.chave, label: t.nome }))}
          aria-label="Tipo de alerta"
        />
        <Select
          className="mini"
          value={sev}
          onChange={(e) => {
            setSev(e.target.value);
            setPagina(1);
          }}
          placeholder="Gravidade: todas"
          options={[{ value: "alta", label: "Alta" }, { value: "media", label: "Média" }, { value: "baixa", label: "Baixa" }]}
          aria-label="Gravidade"
        />
      </div>
      {/* UX-26: sem isto o filtro «Tipo» só tinha «todos», como se não houvesse tipo de alerta */}
      <ErroOpcoes q={cfg} oque="os tipos de alerta" />
      {q.isPending && <Spinner />}
      {q.error && <div className="seg-erro" role="alert">Não foi possível carregar os alertas.</div>}
      {q.data && q.data.items.length === 0 && (
        <Empty icon={<ShieldCheck size={28} />} title="Nenhum alerta" text={`Nenhuma ocorrência. Os alertas são mantidos por ${cfg.data?.dias_guarda ?? 90} dias.`} />
      )}
      {q.data && q.data.items.length > 0 && (
        <>
          <TabelaResponsiva rotulo="Segurança"
            className="table-wrap reveal seg-tabela"
            colunas={[
              { id: "0", label: "Data e hora", prioridade: 2 },
              { id: "1", label: "Alerta", prioridade: 1, principal: true },
              { id: "2", label: "Gravidade", prioridade: 1 },
              { id: "3", label: "Rede", prioridade: 2 },
              { id: "4", label: "Avisadas", prioridade: 3 },
            ]}
          >
            <table>
              <thead>
                <tr>
                  <th>Data e hora</th>
                  <th>Alerta</th>
                  <th>Gravidade</th>
                  <th>Rede</th>
                  <th>Avisadas</th>
                </tr>
              </thead>
              <tbody>
                {q.data.items.map((a) => (
                  <tr key={a.id} data-testid="seg-linha" data-tipo={a.tipo}>
                    <td>{quando(a.ocorrido_em)}</td>
                    <td className="seg-texto">
                      <b>{a.titulo}</b>
                      <small className="muted">{a.texto}</small>
                    </td>
                    <td>
                      <span className={`status ${SEV[a.severidade].classe}`}>{SEV[a.severidade].texto}</span>
                    </td>
                    <td>{a.ip || "—"}</td>
                    <td>{a.destinatarios}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </TabelaResponsiva>
          {paginas > 1 && (
            <div className="seg-pag">
              <BotoesPagina pagina={pagina} total={q.data?.total} tamanho={q.data?.per_page ?? 25} paginar={setPagina}
                meio={<span className="muted">Página {pagina} de {paginas}</span>} />
            </div>
          )}
        </>
      )}
    </>
  );
}

// SES-01: as sessões abertas de quem está logado. Encerrar revoga o acesso na hora (renovar e usar o acesso curto já emitido).
type SessaoAtiva = { id: string; aparelho: string; rede?: string; entrou_em: string; ultimo_uso_em: string; atual: boolean; confiavel?: boolean };

function Sessoes() {
  const toast = useToast();
  const qc = useQueryClient();
  const { confirm, node } = useConfirm();
  const [ocupada, setOcupada] = useState("");
  const q = useQuery({ queryKey: ["minhas-sessoes"], queryFn: () => api.call(api.client.GET("/eu/sessoes")) as Promise<{ itens: SessaoAtiva[] }> });
  const itens = q.data?.itens ?? [];

  async function encerrar(x: SessaoAtiva) {
    const ok = await confirm(
      x.atual ? "Sair deste aparelho?" : "Encerrar esta sessão?",
      x.atual ? "Você será desconectado agora e precisará entrar novamente." : `${x.aparelho} será desconectado. O usuário desse aparelho precisará entrar novamente.`,
      x.atual ? "Sair" : "Encerrar",
      true,
    );
    if (!ok) return;
    setOcupada(x.id);
    try {
      const r = (await api.call(api.client.DELETE("/eu/sessoes/{id}", { params: { path: { id: x.id } } }))) as { atual: boolean };
      if (r.atual) {
        await session.logout();
        return;
      }
      toast("Sessão encerrada.");
      await qc.invalidateQueries({ queryKey: ["minhas-sessoes"] });
    } catch (e) {
      toast(msgErro(e, "Não foi possível encerrar a sessão."));
    } finally {
      setOcupada("");
    }
  }

  async function encerrarOutras() {
    const ok = await confirm("Encerrar as outras sessões?", "Todos os outros aparelhos serão desconectados e apenas este permanece conectado.", "Encerrar as outras", true);
    if (!ok) return;
    setOcupada("outras");
    try {
      const r = (await api.call(api.client.POST("/eu/sessoes/encerrar-outras"))) as { encerradas: number };
      toast(r.encerradas === 1 ? "1 sessão encerrada." : `${r.encerradas} sessões encerradas.`);
      await qc.invalidateQueries({ queryKey: ["minhas-sessoes"] });
    } catch (e) {
      toast(msgErro(e, "Não foi possível encerrar as sessões."));
      return;
    } finally {
      setOcupada("");
    }
    await passkeysDoConsole();
  }

  // console-55: passkey abre sessão nova sem a senha. Quem é dono da plataforma e tem alguma fica sabendo e pode tirar todas; para os
  // demais o total é zero e nada aparece.
  async function passkeysDoConsole() {
    // a conferência que falha não vira aviso: quase ninguém é dono da plataforma e as sessões já foram encerradas
    const total = await api.call(api.client.GET("/eu/passkeys-console")).then((r) => r.total, () => 0);
    if (!total) return;
    try {
      const ok = await confirm(
        total === 1 ? "Você ainda tem 1 passkey do console" : `Você ainda tem ${total} passkeys do console`,
        "Uma passkey abre uma sessão nova no console do dono. Se não reconhece alguma, remova todas: a sua senha, o aplicativo autenticador e os códigos de recuperação permanecem válidos.",
        "Remover todas", true, "Manter");
      if (!ok) return;
      const r = await api.call(api.client.POST("/eu/passkeys-console/apagar"));
      toast(r.total === 1 ? "1 passkey removida." : `${r.total} passkeys removidas.`);
    } catch (e) {
      toast(msgErro(e, "Não foi possível remover as passkeys do console."));
    }
  }

  return (
    <>
      {node}
      <section className="seg-card reveal" aria-label="Aparelhos e sessões">
        <h3>Aparelhos e sessões</h3>
        <p className="muted seg-intro">Sessões abertas na sua conta. Não reconhece algum aparelho? Encerre a sessão e altere a senha. São armazenados apenas o navegador, o sistema e o início do endereço de IP.</p>
        {q.isPending && <Spinner />}
        {q.error && <div className="seg-erro" role="alert">Não foi possível carregar as sessões.</div>}
        {q.data && itens.length === 0 && <Empty icon={<ShieldCheck size={28} />} title="Nenhuma sessão aberta" text="Entre novamente para ver os aparelhos." />}
        {itens.length > 0 && (
          <ul className="seg-sessoes" data-testid="sessoes-lista">
            {itens.map((x) => (
              <li key={x.id} className="seg-sessao" data-testid="sessao-linha" data-atual={x.atual ? "1" : "0"}>
                <span className="seg-sessao-ic" aria-hidden="true">{/ em (Android|iOS)$/.test(x.aparelho) ? <DeviceMobile size={22} /> : <Laptop size={22} />}</span>
                <div className="seg-sessao-txt">
                  <b>
                    {x.aparelho}
                    {x.atual && <span className="status s-ok seg-atual">Este aparelho</span>}
                    {x.confiavel && <span className="status s-draft seg-atual">Confiável</span>}
                  </b>
                  <small className="muted">
                    {x.rede ? `Rede ${x.rede} · ` : ""}acesso em {quando(x.entrou_em)} · último uso {quando(x.ultimo_uso_em)}
                  </small>
                </div>
                <button className="btn" disabled={ocupada !== ""} onClick={() => void encerrar(x)} aria-label={`Encerrar a sessão de ${x.aparelho}`}>
                  {x.atual ? "Sair" : "Encerrar"}
                </button>
              </li>
            ))}
          </ul>
        )}
        {itens.some((x) => !x.atual) && (
          <div className="seg-rodape">
            <button className="btn danger" disabled={ocupada !== ""} onClick={() => void encerrarOutras()}>
              Encerrar as outras
            </button>
          </div>
        )}
      </section>
      <Suspense fallback={null}><EmergenciaCartao /></Suspense>
      <Suspense fallback={<Spinner />}><MeuAcesso /></Suspense>
      <Suspense fallback={<Spinner />}><MeuHistoricoAcesso /></Suspense>
    </>
  );
}

function Configuracao() {
  const auditor = useCan()("config.seguranca");
  const toast = useToast();
  const qc = useQueryClient();
  const { data, isPending, error } = useQuery({ queryKey: ["seguranca-config"], queryFn: () => api.call(api.client.GET("/config/seguranca")) as Promise<Cfg> });
  const [desligados, setDesligados] = useState<string[]>([]);
  const [dest, setDest] = useState<string[]>([]);
  const [todos, setTodos] = useState(true);
  const [sino, setSino] = useState(true);
  const [email, setEmail] = useState(true);
  const [erro, setErro] = useState("");
  const [salvando, setSalvando] = useState(false);
  useEffect(() => {
    if (!data) return;
    setDesligados(data.tipos.filter((t) => !t.ativo).map((t) => t.chave));
    setDest(data.destinatarios);
    setTodos(data.destinatarios.length === 0);
    setSino(data.sino);
    setEmail(data.email);
  }, [data]);

  const alterna = (lista: string[], v: string) => (lista.includes(v) ? lista.filter((x) => x !== v) : [...lista, v]);
  async function salvar() {
    setErro("");
    if (!todos && dest.length === 0) {
      setErro("Selecione pelo menos uma pessoa, ou marque «Todos os administradores».");
      return;
    }
    setSalvando(true);
    try {
      await api.call(api.client.PUT("/config/seguranca", { body: { desligados, destinatarios: todos ? [] : dest, sino, email } }));
      await qc.invalidateQueries({ queryKey: ["seguranca-config"] });
      toast("Configuração de segurança salva.");
    } catch (e) {
      setErro(msgErro(e, "Não foi possível salvar."));
    } finally {
      setSalvando(false);
    }
  }

  const grupos = data ? [...new Set(data.tipos.map((t) => t.grupo))] : [];
  return (
    <>
      {erro && <div className="seg-erro" role="alert">{erro}</div>}
      {isPending && <Spinner />}
      {error && <div className="seg-erro" role="alert">Não foi possível carregar a configuração.</div>}
      {data && (
        <>
          <section className="seg-card reveal" aria-label="Canais de aviso">
            <h3>Canais de aviso</h3>
            <div className="toggle-row">
              <div>
                <b>No sino do sistema</b>
                <small>Aviso crítico no sino de cada pessoa selecionada.</small>
              </div>
              <Switch checked={sino} onChange={setSino} label="Avisar no sino" />
            </div>
            <div className="toggle-row">
              <div>
                <b>Por e-mail</b>
                <small>Enviado pelo servidor de e-mail da empresa ou, sem ele, pelo da plataforma. O e-mail contém apenas o início do IP.</small>
              </div>
              <Switch checked={email} onChange={setEmail} label="Avisar por e-mail" />
            </div>
            <fieldset className="seg-dest">
              <legend>Destinatários</legend>
              <label className="ck">
                <input type="checkbox" checked={todos} onChange={(e) => setTodos(e.target.checked)} /> Todos os administradores (quem gerencia grupos de acesso)
              </label>
              {!todos &&
                data.administradores.map((u) => (
                  <label key={u.id} className="ck">
                    <input type="checkbox" checked={dest.includes(u.id)} onChange={() => setDest(alterna(dest, u.id))} /> {u.nome} <small className="muted">{u.email}</small>
                  </label>
                ))}
            </fieldset>
          </section>
          {grupos.map((g) => (
            <section key={g} className="seg-card reveal" aria-label={g}>
              <h3>{g}</h3>
              {data.tipos
                .filter((t) => t.grupo === g)
                .map((t) => (
                  <div key={t.chave} className="toggle-row" data-testid={`seg-tipo-${t.chave}`}>
                    <div>
                      <b>{t.nome}</b>
                      <small>{t.descricao}</small>
                    </div>
                    <Switch checked={!desligados.includes(t.chave)} onChange={() => setDesligados(alterna(desligados, t.chave))} label={`Receber: ${t.nome}`} />
                  </div>
                ))}
            </section>
          ))}
          <div className="seg-rodape">
            <button className="btn primary" onClick={salvar} disabled={salvando} data-testid="seg-salvar">
              Salvar
            </button>
          </div>
          {auditor && <DeteccaoAnomalias />}
        </>
      )}
    </>
  );
}

const limitesAnomalia: [keyof Schemas["LimitesAnomalia"], string, number, number][] = [
  ["exportacao_minimo", "Linhas exportadas por dia", 1, 1000000],
  ["varredura_clientes", "Clientes distintos em 30 minutos", 10, 100000],
  ["amostras", "Acessos para definir o horário habitual", 1, 10000],
  ["aparelho_horas", "Aparelho novo por quantas horas", 1, 168],
  ["fatiamento_pct", "Vendas fracionadas (% do limite livre)", 50, 99],
  ["teto_pct", "Teto mensal usado antes do dia 10 (%)", 1, 99],
  ["cancelamentos", "Cancelamentos ou devoluções em 24 h", 1, 1000],
  ["janela_horas", "Horas até retirar a permissão", 1, 168],
  ["negacoes_rajada", "Acessos recusados em 10 minutos", 5, 10000],
  ["ia_gasto_minimo", "Limite diário de gasto de IA sem aviso (micro-dólares)", 1000, 1000000000],
  ["ia_sondagem", "Ferramentas de IA recusadas em 30 minutos", 3, 10000],
  ["carimbo_decisoes", "Decisões no dia antes de avaliar o ritmo", 2, 10000],
  ["carimbo_segundos", "Segundos entre decisões (mediana)", 1, 3600],
  ["circular_pedidos", "Aprovações cruzadas no mês, em cada sentido", 1, 1000],
  ["delegacao_pessoas", "Pessoas delegando à mesma pessoa", 2, 50],
];

function DeteccaoAnomalias() {
  const toast = useToast();
  const qc = useQueryClient();
  const q = useQuery({ queryKey: ["anomalias-config"], queryFn: () => api.call(api.client.GET("/acesso/anomalias/config")) });
  const [edicao, setEdicao] = useState<Schemas["ConfigAnomalias"]>();
  const cfg = edicao ?? q.data;
  const { executar: salvar, ocupado } = useAcaoUnica(async () => {
    if (!edicao) return;
    try {
      const salva = await api.call(api.client.PUT("/acesso/anomalias/config", { body: edicao }));
      qc.setQueryData(["anomalias-config"], salva);
      setEdicao(undefined);
      toast("Detecção de anomalias salva.");
    } catch (e) {
      toast(msgErro(e, "Não foi possível salvar a detecção de anomalias."));
    }
  });
  if (q.isPending) return <Spinner />;
  if (q.error || !cfg) return <ErroCarregar q={q} oque="a detecção de anomalias" />;
  return (
    <section className="seg-card reveal" aria-label="Detecção de anomalias">
      <h3>Detecção de anomalias</h3>
      <div className="toggle-row">
        <div>
          <b>Detectar comportamento fora do padrão</b>
          <small>A cada 15 minutos, as regras de comportamento selecionadas acima são verificadas. O histórico de cada pessoa é atualizado à noite com os últimos 30 dias.</small>
        </div>
        <Switch checked={cfg.ativa} onChange={(ativa) => !ocupado && setEdicao({ ...cfg, ativa })} label="Detectar comportamento fora do padrão" />
      </div>
      {cfg.ativa && (
        <div className="seg-regra">
          {limitesAnomalia.map(([chave, label, min, max]) => (
            <Field key={chave} label={label}>
              <InputInteiro aria-label={label} value={cfg.limites[chave]} min={min} max={max} disabled={ocupado}
                onChange={(valor) => setEdicao({ ...cfg, limites: { ...cfg.limites, [chave]: valor ?? undefined } })} />
            </Field>
          ))}
        </div>
      )}
      <div className="seg-rodape">
        <button className="btn primary" onClick={() => void salvar()} disabled={!edicao || ocupado || limitesAnomalia.some(([chave]) => cfg.limites[chave] == null)} aria-busy={ocupado}>Salvar detecção</button>
      </div>
    </section>
  );
}
