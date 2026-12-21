import { usdDeMicro } from "../lib/numeros";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api, useCan } from "../lib/session";
import { ErroCarregar, ErroOpcoes } from "../ui/ErroCarregar";
import { Field, InputInteiro, Select, Spinner, useToast } from "../ui/ui";
import { useSujeitosAcesso } from "./AcessoCampos";

type Rascunho = {
  versao: number; herda: boolean; modulos: string[]; modulos_negados: string[]; propostas: string[]; propostas_negadas: string[];
  canais: string[]; canais_negados: string[]; campos: Record<string, string>; dias: number; teto_dia?: number; teto_mes?: number; expurgo: boolean;
};
type Perfil = {
  catalogo: Record<string, string>; propostas: Record<string, string>; canais_catalogo: string[]; classes: { classe: string; nome: string; modos: string[] }[];
  efetivos: string[]; rascunho: Rascunho; publicado: boolean; tem_rascunho: boolean; modo: "compat" | "sombra" | "ativo";
};
type Uso = { total_microusd: number; itens: { rotulo: string; chamadas: number; custo_microusd: number }[] };
type Tipo = "empresa" | "grupo" | "usuario";

const NOME_CANAL: Record<string, string> = { app: "Assistente no sistema", whatsapp: "Atendimento por WhatsApp", voz: "Voz", mcp: "MCP e agentes externos" };
const NOME_MODO: Record<string, string> = { ver: "Mostrar", mascarar: "Mascarar", ocultar: "Ocultar", revelar: "Revelar" };
const MICRO = 1_000_000;
// o modo do motor é da empresa e hoje não se muda pela tela: o aviso diz se o perfil publicado já barra alguma coisa
const AVISO_MODO: Record<Perfil["modo"], string> = {
  ativo: "A IA por perfil está ativa nesta empresa: o perfil publicado vale assim que for publicado.",
  sombra: "A IA por perfil está em teste nesta empresa: o perfil publicado só registra o que barraria, nada é barrado ainda.",
  compat: "A IA por perfil ainda não está ligada nesta empresa: o perfil publicado fica guardado e não barra nada até a ativação.",
};

async function consultar<T>(rota: string, metodo = "GET", dados?: unknown): Promise<T> {
  const resposta = await api.fetch(new Request("/v1" + rota, dados === undefined && metodo === "GET" ? {} : {
    method: metodo, headers: { "Content-Type": "application/json" }, body: JSON.stringify(dados ?? {}),
  }));
  if (!resposta.ok) {
    // melhor-esforço: o motivo vem do corpo do erro; sem corpo legível vale a frase padrão logo abaixo
    const corpo = await resposta.json().catch(() => null) as { detail?: string } | null;
    throw new Error(corpo?.detail || (resposta.status === 409 ? "O rascunho mudou. Recarregue para revisar." : "Não foi possível acessar o perfil de IA."));
  }
  return resposta.json();
}

export default function AcessoIA() {
  const can = useCan();
  const [tipo, tipoDe] = useState<Tipo>("empresa");
  const [id, selecionar] = useState("");
  const { grupos, pessoas, opcoes } = useSujeitosAcesso(tipo === "empresa" ? "grupo" : tipo);
  const pronto = tipo === "empresa" || !!id;
  const rota = "/acesso/ia?" + new URLSearchParams(tipo === "empresa" ? { sujeito_tipo: tipo } : { sujeito_tipo: tipo, sujeito_id: id });
  const perfil = useQuery({ queryKey: [rota], queryFn: () => consultar<Perfil>(rota), enabled: pronto });
  return <section className="acesso-campos" aria-label="Perfil de IA">
    <h3>Perfil de IA</h3>
    <p className="muted">A IA só pode usar o que a pessoa já tem permissão para fazer. Salvar um rascunho não altera o acesso atual: só Publicar passa a valer.</p>
    <div className="cmp-escolha">
      <Field label="Perfil de"><Select value={tipo} onChange={e => { tipoDe(e.target.value as Tipo); selecionar(""); }}
        options={[{ label: "Empresa", value: "empresa" }, { label: "Grupo", value: "grupo" }, { label: "Pessoa", value: "usuario" }]} /></Field>
      {tipo !== "empresa" && <Field label={tipo === "grupo" ? "Grupo" : "Pessoa"}><Select placeholder="Escolha" value={id} onChange={e => selecionar(e.target.value)} options={opcoes} /></Field>}
    </div>
    {tipo !== "empresa" && <ErroOpcoes q={tipo === "grupo" ? grupos : pessoas} oque="as opções de acesso" />}
    {pronto && (perfil.isPending ? <Spinner /> : perfil.data ? <Editor key={rota + ":" + perfil.data.rascunho.versao + perfil.data.publicado + perfil.data.tem_rascunho} tipo={tipo} rota={rota} perfil={perfil.data} /> : <ErroCarregar q={perfil} oque="o perfil de IA" />)}
    {can("ia.usar") && <MeuUso />}
    {(can("ia.ver") || can("config.ia")) && <UsoIA />}
  </section>;
}

function alternar(lista: string[], chave: string, ligado: boolean) {
  return ligado ? [...lista.filter(x => x !== chave), chave] : lista.filter(x => x !== chave);
}

function Editor({ perfil, rota, tipo }: { perfil: Perfil; rota: string; tipo: Tipo }) {
  const [r, editar] = useState<Rascunho>({ ...perfil.rascunho, campos: perfil.rascunho.campos ?? {} });
  const [sujo, sujar] = useState(false);
  const [erro, avisar] = useState("");
  const [ocupado, ocupar] = useState(false);
  const qc = useQueryClient();
  const toast = useToast();
  const mudar = (n: Rascunho) => { editar(n); sujar(true); };
  async function salvar() {
    ocupar(true); avisar("");
    try {
      qc.setQueryData([rota], await consultar<Perfil>(rota, "PUT", r));
      toast("Rascunho salvo.");
    } catch (e) { avisar((e as Error).message); } finally { ocupar(false); }
  }
  async function publicar() {
    ocupar(true); avisar("");
    try {
      qc.setQueryData([rota], await consultar<Perfil>(rota.replace("/acesso/ia?", "/acesso/ia/publicar?"), "POST", { versao: perfil.rascunho.versao }));
      await qc.invalidateQueries({ queryKey: ["uso-ia"] });
      toast("Perfil de IA publicado.");
    } catch (e) { avisar((e as Error).message); } finally { ocupar(false); }
  }
  function marcas(campo: "modulos" | "propostas", itens: Record<string, string>, desligado = false) {
    return Object.entries(itens).map(([chave, nome]) => <label key={campo + chave} className="cmp-linha">
      <span className="cmp-nome">{nome.replaceAll("_", " ")}</span>
      <input type="checkbox" disabled={desligado} checked={r[campo].includes(chave)} onChange={e => mudar({ ...r, [campo]: alternar(r[campo], chave, e.target.checked) })} />
    </label>);
  }
  function bloqueios(campo: "modulos_negados" | "propostas_negadas", itens: Record<string, string>) {
    return Object.entries(itens).map(([chave, nome]) => <label key={campo + chave} className="cmp-linha">
      <span className="cmp-nome">{nome.replaceAll("_", " ")}</span>
      <input type="checkbox" aria-label={"Bloquear " + nome.replaceAll("_", " ")} checked={r[campo].includes(chave)} onChange={e => mudar({ ...r, [campo]: alternar(r[campo], chave, e.target.checked) })} />
    </label>);
  }
  const dolares = (v?: number) => (v == null ? null : Math.floor(v / MICRO));
  return <div className="cmp-bloco">
    <p className="muted" data-testid="ia-modo" role="status">{AVISO_MODO[perfil.modo] ?? AVISO_MODO.compat}</p>
    <p>{perfil.publicado ? "Há um perfil publicado." : "Nada publicado: vale o comportamento de sempre."}{perfil.tem_rascunho ? " Há um rascunho não publicado." : ""}</p>
    {perfil.efetivos.length > 0 && <p>Módulos da pessoa segundo as regras salvas — {perfil.efetivos.map(m => perfil.catalogo[m] ?? "Núcleo").join(", ")}</p>}
    <label className="cmp-linha">Herdar módulos e propostas<input type="checkbox" checked={r.herda} onChange={e => mudar({ ...r, herda: e.target.checked, modulos: e.target.checked ? [] : r.modulos, propostas: e.target.checked ? [] : r.propostas })} /></label>
    {!r.herda && <><h4>Módulos liberados</h4>{marcas("modulos", perfil.catalogo)}
      <h4>Propostas liberadas</h4>{marcas("propostas", perfil.propostas)}</>}
    <h4>Módulos bloqueados</h4>{bloqueios("modulos_negados", perfil.catalogo)}
    <h4>Propostas bloqueadas</h4>{bloqueios("propostas_negadas", perfil.propostas)}
    <h4>Canais</h4>
    {perfil.canais_catalogo.map(c => <div className="cmp-linha" key={c}><span className="cmp-nome">{NOME_CANAL[c] ?? c}</span>
      <Select aria-label={"Canal " + (NOME_CANAL[c] ?? c)} value={r.canais_negados.includes(c) ? "negar" : r.canais.includes(c) ? "liberar" : "herdar"}
        onChange={e => mudar({ ...r, canais: alternar(r.canais, c, e.target.value === "liberar"), canais_negados: alternar(r.canais_negados, c, e.target.value === "negar") })}
        options={[{ label: "Herdar", value: "herdar" }, { label: "Só os liberados", value: "liberar" }, { label: "Bloquear", value: "negar" }]} /></div>)}
    <h4>Campos sensíveis para a IA</h4>
    {perfil.classes.map(c => <div className="cmp-linha" key={c.classe}><span className="cmp-nome">{c.nome}</span>
      <Select aria-label={"Campo " + c.nome} value={r.campos[c.classe] ?? ""}
        onChange={e => { const campos = { ...r.campos }; if (e.target.value) campos[c.classe] = e.target.value; else delete campos[c.classe]; mudar({ ...r, campos }); }}
        options={[{ label: "Herdar", value: "" }, ...c.modos.map(m => ({ label: NOME_MODO[m] ?? m, value: m }))]} /></div>)}
    <label className="cmp-linha">Histórico que a IA lê, em dias (vazio herda)<InputInteiro min={1} max={365} vazio={0} value={r.dias || null} onChange={n => mudar({ ...r, dias: n ?? 0 })} /></label>
    {tipo === "grupo" && <>
      <label className="cmp-linha">Teto de IA do grupo por dia, em US$ (vazio = sem teto)<InputInteiro min={0} value={dolares(r.teto_dia)} onChange={n => mudar({ ...r, teto_dia: n == null ? undefined : n * MICRO })} /></label>
      <label className="cmp-linha">Teto de IA do grupo por mês, em US$ (vazio = sem teto)<InputInteiro min={0} value={dolares(r.teto_mes)} onChange={n => mudar({ ...r, teto_mes: n == null ? undefined : n * MICRO })} /></label></>}
    {tipo === "empresa" && <label className="cmp-linha"><span>Guardar a escolha de expurgo de conversas antigas<br /><small className="muted">Hoje não apaga nenhuma conversa: só registra a escolha.</small></span><input type="checkbox" checked={r.expurgo} onChange={e => mudar({ ...r, expurgo: e.target.checked })} /></label>}
    {erro && <p role="alert">{erro}</p>}
    <div className="ap-acoes">
      <button type="button" className="btn" disabled={ocupado || !sujo} aria-busy={ocupado} onClick={salvar}>Salvar rascunho</button>
      <button type="button" className="btn primary" disabled={ocupado || sujo || !perfil.tem_rascunho} aria-busy={ocupado} onClick={publicar}>Publicar perfil</button>
    </div>
  </div>;
}

function MeuUso() {
  const q = useQuery({ queryKey: ["meu-uso-ia"], queryFn: () => consultar<{ dia_microusd: number; mes_microusd: number; teto_dia?: number; teto_mes?: number }>("/eu/ia/uso") });
  return <div className="cmp-bloco"><h3>Meu uso de IA</h3>
    {q.isPending ? <Spinner /> : !q.data ? <ErroCarregar q={q} oque="o seu uso de IA" /> : <>
      <p>Hoje — {usdDeMicro(q.data.dia_microusd)}{q.data.teto_dia != null ? ` de ${usdDeMicro(q.data.teto_dia)}` : ""}</p>
      <p>No mês — {usdDeMicro(q.data.mes_microusd)}{q.data.teto_mes != null ? ` de ${usdDeMicro(q.data.teto_mes)}` : ""}</p></>}
  </div>;
}

function UsoIA() {
  const [por, agrupar] = useState("canal");
  const q = useQuery({ queryKey: ["uso-ia", por], queryFn: () => consultar<Uso>("/ia/uso/relatorio?agrupar=" + por) });
  return <div className="cmp-bloco"><h3>Uso de IA</h3>
    <Field label="Agrupar por"><Select value={por} onChange={e => agrupar(e.target.value)} options={["Canal", "Origem", "Grupo", "Pessoa"].map(label => ({ label, value: label.toLowerCase() }))} /></Field>
    {q.isPending ? <Spinner /> : !q.data ? <ErroCarregar q={q} oque="o uso de IA" /> : <>
      <p>Total do mês — {usdDeMicro(q.data.total_microusd)}</p>
      {por === "grupo" && <p>Uma chamada pode contar para vários grupos. O total conta cada chamada uma vez.</p>}
      {q.data.itens.map(i => <div className="cmp-linha" key={i.rotulo}><span className="cmp-nome">{i.rotulo}</span><span>{i.chamadas} chamadas · {usdDeMicro(i.custo_microusd)}</span></div>)}
    </>}
  </div>;
}
