import { PhoneCall, Plus } from "@phosphor-icons/react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { useNavigate, useRouterState } from "@tanstack/react-router";
import { lazy, Suspense, useEffect, useMemo, useState, type ReactNode } from "react";
import { celular } from "../../lib/celular";
import { api, useCan } from "../../lib/session";
import { useModoUI } from "../../shell/modo-ui";
import { SemConexao } from "../../ui/celular/Estados";
import { ErroCarregar, ErroOpcoes, estadoDaLista } from "../../ui/ErroCarregar";
import { Button, Empty, Select, Spinner, Switch, useToast } from "../../ui/ui";
import { addDias, CAMADAS, chaveItem, diaLongo, hojeISO, horaDe, tipoDe, type Item, type Prefs } from "./comum";
import { DetalheItem, FormularioItem, useRecarregarAgenda } from "./Formulario";
import "./agenda.css";

// CEL-18: no celular o corpo é o mesmo, na moldura com o topo próprio
const MolduraCelular = lazy(() => import("../../ui/celular/MolduraCelular"));

/** Agenda › Tarefas e Agenda › Retornos: o que está em aberto, do mais atrasado ao mais distante. */
export function AgendaAbertos({ tipo }: { tipo: "tarefa" | "retorno" }) {
  const can = useCan();
  const toast = useToast();
  const recarregar = useRecarregarAgenda();
  const hoje = hojeISO();
  const [detalhe, setDetalhe] = useState<Item | null>(null);
  const [form, setForm] = useState<{ item: Item | null } | null>(null);
  // «Criar novo» do celular chega com `?novo=1`: tira o parâmetro e só então abre o formulário, para o «voltar» do aparelho fechá-lo
  const nav = useNavigate();
  const pedidoNovo = useRouterState({ select: (s) => tipo === "tarefa" && !!(s.location.search as { novo?: unknown }).novo });
  const podeEditar = can("agenda.editar");
  useEffect(() => {
    if (!pedidoNovo) return;
    void nav({ to: "/agenda/tarefas", search: {} as never, replace: true }).then(() => {
      if (podeEditar) setForm({ item: null });
    });
  }, [pedidoNovo, podeEditar, nav]);
  const dados = useQuery({
    queryKey: ["agenda", "abertos", tipo],
    queryFn: () => api.call(api.client.GET("/agenda", { params: { query: { de: hoje, ate: addDias(hoje, 90), abertos: true, tipos: tipo, camadas: "meus" } } })),
  });
  const concluir = useMutation({
    mutationFn: (it: Item) => api.call(api.client.POST("/agenda/itens/{id}/concluir", { params: { path: { id: it.id } }, body: { ocorrencia: it.ocorrencia || undefined } })),
    onSuccess: () => { recarregar(); toast(tipo === "tarefa" ? "Tarefa concluída" : "Retorno concluído"); },
    onError: (e: Error) => toast(e.message || "Não foi possível concluir.", "erro"),
  });
  const itens = dados.data?.itens ?? [];
  const grupos: [string, Item[]][] = [
    ["Atrasados", itens.filter((i) => i.dia < hoje)],
    ["Hoje", itens.filter((i) => i.dia === hoje)],
    ["Próximos", itens.filter((i) => i.dia > hoje)],
  ];
  const nome = tipo === "tarefa" ? "Tarefas" : "Retornos";
  // o mesmo objeto a cada desenho: um novo apagaria o que foi digitado ao girar o aparelho
  const rascunho = useMemo(() => ({ tipo }), [tipo]);
  const Ic = tipoDe(tipo).icone;
  const celular = useModoUI() === "celular";
  const criar = tipo === "tarefa" ? "Nova tarefa" : "Novo retorno";
  const lista = (
    <>
      {dados.isPaused && !dados.data && celular ? <SemConexao aoTentar={() => void dados.refetch()} /> : dados.isPending && !dados.isError ? <Spinner /> : dados.isError ? (celular ? <ErroCarregar q={dados} oque={tipo === "tarefa" ? "as tarefas" : "os retornos"} /> : <Empty title="Não foi possível carregar" text="Tente novamente em instantes." />) : itens.length === 0 ? (
        <Empty icon={<Ic />} title={tipo === "tarefa" ? "Nenhuma tarefa em aberto" : "Nenhum retorno em aberto"} text={tipo === "retorno" ? "Agende um retorno pela ficha do cliente, por um orçamento ou por uma venda." : "Crie uma tarefa para registrar o lembrete."} />
      ) : (
        <div className="ag-cartao" data-testid="agenda-abertos">
          {grupos.filter(([, l]) => l.length).map(([titulo, l]) => (
            <section key={titulo}>
              <div className="ag-lday" style={{ position: "static" }}>{titulo}<small>{l.length}</small></div>
              {l.map((it) => (
                <div key={chaveItem(it)} style={{ display: "flex", alignItems: "center", paddingLeft: 12, borderBottom: "1px solid var(--border)" }}>
                  {tipo === "tarefa" && can("agenda.editar") && <button type="button" className="ag-cb" role="checkbox" aria-checked={false} aria-label="Concluir tarefa" onClick={() => concluir.mutate(it)}><span style={{ fontSize: 0 }}>.</span></button>}
                  <button type="button" className="ag-lrow" style={{ ["--lc" as string]: "var(--accent)", borderBottom: 0 }} onClick={() => setDetalhe(it)} data-testid="agenda-item">
                    <span className="tm">{it.dia_todo ? diaLongo(it.dia).split(",")[1]?.trim() : horaDe(it.inicio)}</span>
                    <span className="bar" />
                    <span className="mid"><b>{tipo === "retorno" ? <PhoneCall weight="fill" /> : null}<span>{it.titulo}</span></b><small>{[it.pessoa_nome, diaLongo(it.dia)].filter(Boolean).join(" · ")}</small></span>
                    <span className="rt">{it.atrasado && <span className="status s-cancel">Atrasado</span>}</span>
                  </button>
                </div>
              ))}
            </section>
          ))}
        </div>
      )}
    </>
  );
  return (
    <>
      {celular ? (
        <Suspense fallback={<Spinner />}>
          <MolduraCelular nome={`agenda-${tipo}`} titulo={nome} classe="ag-abertos" acoes={[can("agenda.editar") ? { rotulo: criar, icone: Plus, aoTocar: () => setForm({ item: null }), testid: "agenda-novo" } : undefined]}>
            {lista}
          </MolduraCelular>
        </Suspense>
      ) : (
        <>
          <div className="page-head reveal">
            <div>
              <div className="eyebrow">Agenda</div>
              <h1>{nome}</h1>
            </div>
            <div className="actions">
              {can("agenda.editar") && <button className="btn primary" onClick={() => setForm({ item: null })} data-testid="agenda-novo"><Plus className="ic" />{criar}</button>}
            </div>
          </div>
          {lista}
        </>
      )}
      <DetalheItem item={detalhe} onFechar={() => setDetalhe(null)} onEditar={(it) => { setDetalhe(null); setForm({ item: it }); }} />
      <FormularioItem aberto={!!form} onFechar={() => setForm(null)} item={form?.item} rascunho={rascunho} />
    </>
  );
}

const VISOES = [["dia", "Dia"], ["semana", "Semana"], ["mes", "Mês"], ["lista", "Lista"]] as const;
const ANTECEDENCIAS = [["", "Sem lembrete"], ["0", "Imediato"], ["15", "15 min antes"], ["30", "30 min antes"], ["60", "1 h antes"], ["1440", "1 dia antes"]] as const;

const MOTIVO_WHATSAPP = {
  sem_canal: "A empresa não tem o WhatsApp ativado; nenhuma mensagem é enviada.",
  sem_celular: "Confirme o celular em «Celular e códigos», no menu da conta, para receber.",
  saiu: "Este número pediu para não receber mensagens (respondeu SAIR).",
  sino_desligado: "O aviso «Lembrete da agenda» está desativado nas suas notificações; o WhatsApp também não é enviado.",
  fora_da_janela: "O WhatsApp oficial entrega apenas até 24 h após uma mensagem sua ao número da empresa.",
} as const;

/** Agenda › Configurações da agenda: visão padrão, camadas ligadas e lembrete padrão. */
export function AgendaConfiguracoes() {
  const toast = useToast();
  const recarregar = useRecarregarAgenda();
  const prefs = useQuery({ queryKey: ["agenda", "prefs"], queryFn: () => api.call(api.client.GET("/agenda/preferencias")) });
  const visao = useQuery({
    queryKey: ["agenda", "camadas-config"],
    queryFn: () => api.call(api.client.GET("/agenda", { params: { query: { de: hojeISO(), ate: hojeISO(), camadas: "meus" } } })),
  });
  // erro-silencioso: serve só à dica «confirme o celular»; sem ela o interruptor continua funcionando
  const meuCelular = useQuery({ queryKey: ["celular-estado"], queryFn: celular.estado });
  const noCelular = useModoUI() === "celular";
  const [p, setP] = useState<Prefs | null>(null);
  useEffect(() => { if (prefs.data) setP(prefs.data); }, [prefs.data]);
  const salva = useMutation({
    mutationFn: () => api.call(api.client.PUT("/agenda/preferencias", { body: p! })),
    onSuccess: () => { recarregar(); toast("Preferências salvas"); },
    onError: (e: Error) => toast(e.message || "Não foi possível salvar.", "erro"),
  });
  // UX-44: sem ler as preferências a tela não abre com o padrão (salvar mandaria o padrão por cima do que a pessoa tinha); mostra o erro
  const cabeca = (
    <div className="page-head reveal">
      <div>
        <div className="eyebrow">Agenda</div>
        <h1>Configurações da agenda</h1>
      </div>
    </div>
  );
  const moldura = (corpo: ReactNode) =>
    noCelular ? (
      <Suspense fallback={<Spinner />}>
        <MolduraCelular nome="agenda-configuracoes" titulo="Configurações da agenda">{corpo}</MolduraCelular>
      </Suspense>
    ) : (
      <>
        {cabeca}
        {corpo}
      </>
    );
  if (!p) return estadoDaLista(prefs, false) === "erro" ? moldura(<ErroCarregar q={prefs} oque="as preferências da agenda" />) : <Spinner />;
  const trancada = (c: string) => visao.data?.camadas.find((x) => x.chave === c)?.estado === "trancada";
  return moldura(
    <>
      <ErroOpcoes q={visao} oque="as camadas liberadas para o seu grupo" />
      <div className="ag-prefs" data-testid="agenda-prefs">
        <div className="ag-cartao" style={{ padding: 16, display: "grid", gap: 12 }}>
          <b>Visão ao abrir</b>
          <span className="seg" role="group" aria-label="Visão padrão" style={{ justifySelf: "start" }}>
            {VISOES.map(([v, r]) => <button key={v} type="button" aria-pressed={p.visao_padrao === v} onClick={() => setP({ ...p, visao_padrao: v })}>{r}</button>)}
          </span>
        </div>
        <div className="ag-cartao" style={{ padding: 16, display: "grid", gap: 8 }}>
          <b>Camadas do sistema</b>
          <small className="muted">Desative o que não deseja ver na agenda. Camadas com cadeado dependem da permissão do seu grupo.</small>
          {CAMADAS.filter((c) => c.chave !== "meus" && c.chave !== "google").map((c) => {
            const lig = !p.camadas_ocultas.includes(c.chave);
            return (
              <div key={c.chave} className="ag-sw">
                <span><b>{c.nome}</b>{trancada(c.chave) && <small>Seu grupo não tem a permissão desta camada</small>}</span>
                <Switch checked={lig && !trancada(c.chave)} label={c.nome} onChange={(v) => !trancada(c.chave) && setP({ ...p, camadas_ocultas: v ? p.camadas_ocultas.filter((x) => x !== c.chave) : [...p.camadas_ocultas, c.chave] })} />
              </div>
            );
          })}
        </div>
        <div className="ag-cartao" style={{ padding: 16, display: "grid", gap: 12 }}>
          <b>Lembrete padrão</b>
          <small className="muted">Aplica-se aos novos itens que não tiverem um aviso definido.</small>
          <div className="ag-chips" role="group" aria-label="Lembrete padrão">
            {ANTECEDENCIAS.map(([v, r]) => <button type="button" key={v} aria-pressed={(p.lembrete_min === null || p.lembrete_min === undefined ? "" : String(p.lembrete_min)) === v} onClick={() => setP({ ...p, lembrete_min: v === "" ? null : Number(v) })}>{r}</button>)}
          </div>
          <div className="ag-sw" data-testid="agenda-prefs-whatsapp">
            <span><b>Avisar também por WhatsApp</b><small>O mesmo aviso do sino, no seu celular confirmado.{prefs.data?.whatsapp_impedimento && <span data-testid="agenda-prefs-whatsapp-motivo"> {prefs.data.whatsapp_impedimento === "sem_celular" && meuCelular.data && !meuCelular.data.disponivel ? "A confirmação de celular não está disponível neste ambiente." : MOTIVO_WHATSAPP[prefs.data.whatsapp_impedimento]}</span>}</small></span>
            <Switch checked={!!p.lembrete_whatsapp} label="Lembrete por WhatsApp" onChange={(v) => setP({ ...p, lembrete_whatsapp: v })} />
          </div>
          <div className="ag-sw">
            <span><b>Avisar também por e-mail</b><small>O mesmo aviso do sino, no seu e-mail de acesso</small></span>
            <Switch checked={p.lembrete_email} label="Lembrete por e-mail" onChange={(v) => setP({ ...p, lembrete_email: v })} />
          </div>
        </div>
        <div className="ag-cartao" style={{ padding: 16, display: "grid", gap: 12 }} data-testid="agenda-prefs-resumo">
          <b>Sua agenda de hoje, por e-mail</b>
          <div className="ag-sw">
            <span><b>Receber «Sua agenda de hoje»</b><small>Um e-mail por dia, apenas para você, com os compromissos, tarefas, retornos e as camadas visíveis. Dias sem itens não geram envio.</small></span>
            <Switch checked={!!p.resumo_email} label="Receber Sua agenda de hoje por e-mail" onChange={(v) => setP({ ...p, resumo_email: v })} />
          </div>
          {p.resumo_email && (
            <label className="f" style={{ display: "grid", gap: 6 }}>
              <span>Horário (Brasília)</span>
              <Select value={String(p.resumo_hora ?? 8)} onChange={(e) => setP({ ...p, resumo_hora: Number(e.target.value) })} aria-label="Horário do resumo" data-testid="agenda-prefs-resumo-hora"
                options={Array.from({ length: 24 }, (_, h) => ({ value: String(h), label: `${String(h).padStart(2, "0")}:00` }))} />
            </label>
          )}
        </div>
        <div><Button className="btn primary" carregando={salva.isPending} onClick={() => salva.mutate()} data-testid="agenda-prefs-salvar">Salvar</Button></div>
      </div>
    </>
  );
}
