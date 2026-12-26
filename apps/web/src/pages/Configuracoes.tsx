import { msgErroLocal, msgErro, msgErroSimples, temErrosDeCampo } from "../lib/erro";
import { RodapePaginacao } from "../ui/Paginacao";
import { acaoConflitoDeEdicao, useEditorVersionado, acaoDoConflito, registroAtualizado } from "../lib/versao-edicao";
import { useModoUI } from "../shell/modo-ui";
import { TabelaResponsiva } from "../ui/ListaCartoes";
import { useRegistrosPorPagina } from "../lib/gerais";
import "./lojas.css";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { Check, Copy, Envelope, EnvelopeSimple, Plus, Robot, ShieldCheck, Trash, UsersThree } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useRouterState } from "@tanstack/react-router";
import { lazy, Suspense, useEffect, useState } from "react";
import "./Grupos.css";
import { AlcanceDoGrupo, useAlcanceGrupo } from "./GrupoAlcance";
import { ROTULO_TIPO, TipoEMatriz, type TipoGrupo } from "./GrupoMatriz";
import { dataHoraBR, digits, limparCNPJ, maskCNPJ, validarCNPJ } from "../lib/format";
import { avisoEnderecoMantido, completarDadosLoja, dadosDaReceita, useCnpjAuto } from "../lib/consulta-cnpj";
import { CnpjStatus } from "../ui/CnpjStatus";
import { AtalhoLogomarca, NovaLoja, useDescarteDaLista } from "../ui/NovaLoja";
import { bloquear, inclui, liberar } from "../lib/permissoes";
import { api, session, useCan, useInvalidateAll, useMe } from "../lib/session";
import { duasEtapas } from "../lib/duas-etapas";
import { guardarNoRascunho } from "../lib/politica-rascunho";
import { IconSwap } from "../ui/IconSwap";
import { useCopiar } from "../ui/useCopiar";
import { Empty, Field, Input, Modal, Select, Spinner, Switch, Tabs, useConfirm, useToast, ThAcoes } from "../ui/ui";
import { SenhaInput } from "../ui/SenhaInput";
import { useAcaoUnica } from "../ui/useAcaoUnica";
import { useAvisarFalha } from "../ui/useAvisarFalha";
import { ErroCarregar, ErroOpcoes, estadoDaLista } from "../ui/ErroCarregar";
import { ehListaTexto, usePrefLocal } from "../lib/prefs-local";
import { linhaClicavel } from "../ui/linhaClicavel";
import { useIrParaErro } from "../lib/ir-para-erro";
import { CelulaAbrir } from "../ui/LinkLinha";
import { useReiniciarAoTrocar } from "../lib/useReiniciarAoTrocar";
import { radiosTeclado } from "../ui/useAbasTeclado";
import { acessoOAuth } from "../lib/acesso-oauth";

export function AplicativosConectados() {
  const registrosPorPagina = useRegistrosPorPagina();
  const qc = useQueryClient();
  const { confirm, node } = useConfirm();
  const [erro, setErro] = useState("");
  const [pagina, setPagina] = useState(1);
  const [busca, setBusca] = useState("");
  const { data, isPending, error } = useQuery({
    queryKey: ["oauth-conexoes", pagina, busca, registrosPorPagina],
    queryFn: () =>
      api.call(
        api.client.GET("/oauth/conexoes", {
          params: {
            query: {
              page: pagina,
              per_page: registrosPorPagina,
              q: busca,
              sort: "autorizado_em",
              order: "desc",
            },
          },
        }),
      ),
  });
  async function revogar(id: string) {
    if (
      !(await confirm(
        "Revogar aplicativo?",
        "O aplicativo perderá o acesso imediatamente.",
        "Revogar",
        true,
      ))
    )
      return;
    try {
      await api.call(
        api.client.DELETE("/oauth/conexoes/{id}", { params: { path: { id } } }),
      );
      await qc.invalidateQueries({ queryKey: ["oauth-conexoes"] });
    } catch (e) {
      setErro(msgErroLocal(e, "Não foi possível revogar."));
    }
  }
  return (
    <>
      <Head titulo="Aplicativos conectados" />
      {node}
      <div style={{ maxWidth: 360, marginBottom: 16 }}>
        <Field label="Buscar aplicativo">
          <Input
            value={busca}
            onChange={(e) => {
              setBusca(e.target.value);
              setPagina(1);
            }}
          />
        </Field>
      </div>
      {(erro || error) && (
        <p role="alert" className="note warn">
          {erro || "Não foi possível carregar os aplicativos."}
        </p>
      )}
      {isPending ? (
        <Spinner />
      ) : (
        <div className="table-wrap">
          <TabelaResponsiva rotulo="Aplicativos conectados" semEnvoltorioDesktop><table>
            <thead>
              <tr>
                <th>Aplicativo / usuário</th>
                <th>Escopos</th>
                <th>Loja</th>
                <th>Autorizado em</th>
                <th>Último uso</th>
                <ThAcoes />
              </tr>
            </thead>
            <tbody>
              {data?.items.map((c) => (
                <tr key={c.id}>
                  <td>
                    {c.nome}
                    <div className="muted">{c.usuario}</div>
                  </td>
                  <td>
                    <span>{acessoOAuth(c.escopos).rotulo}</span>
                    <div className="muted">{c.escopos.join(", ")}</div>
                  </td>
                  <td>{c.loja}</td>
                  <td>{dataHoraBR(c.autorizado_em)}</td>
                  <td>{c.ultimo_uso ? dataHoraBR(c.ultimo_uso) : "Nunca"}</td>
                  <td>
                    <button className="btn" onClick={() => revogar(c.id)}>
                      Revogar
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table></TabelaResponsiva>
          {!data?.items.length && <p className="empty">Nenhum aplicativo conectado.</p>}
          <RodapePaginacao pagina={pagina} total={data?.total ?? 0} tamanho={registrosPorPagina} paginar={setPagina} texto={<>Página {pagina} · {data?.total ?? 0} conexões</>} disposicao="centro" style={{ padding: "12px 16px" }} />
        </div>
      )}
    </>
  );
}

export function ConfigTabs() {
  const path = useRouterState({ select: (s) => s.location.pathname });
  const nav = useNavigate();
  const can = useCan();
  const items = [
    { value: "/configuracoes/lojas", label: "Lojas", perm: "config.lojas" },
    { value: "/configuracoes/grupos", label: "Grupos de acesso", perm: "config.grupos" },
    { value: "/configuracoes/equipes", label: "Equipes", perm: "config.equipes.ver|config.equipes" },
    { value: "/configuracoes/avisos-email", label: "Avisos por e-mail", perm: "config.avisos" },
    { value: "/configuracoes/seguranca", label: "Segurança", perm: "config.seguranca|config.grupos" },
    { value: "/configuracoes/cobranca", label: "Cobrança", perm: "config.cobranca" },
    { value: "/configuracoes/satisfacao", label: "Satisfação", perm: "config.satisfacao" },
    { value: "/configuracoes/condicoes-pagamento", label: "Condições de pagamento", perm: "financeiro.auxiliares.ver" },
    { value: "/configuracoes/fechamento", label: "Fechamento", perm: "config.fechamento|config.fechamento.excecao" },
    { value: "/configuracoes/alcada", label: "Alçada", perm: "config.alcada" },
    { value: "/configuracoes/credito-preautorizado", label: "Crédito pré-autorizado", perm: "alcada.ver|alcada.aprovar|config.grupos" },
    { value: "/configuracoes/chaves-api", label: "Chaves de API (MCP)", perm: "config.chaves_api" },
    { value: "/configuracoes/aprovacoes-mcp", label: "Aprovações de agentes", perm: "mcp.aprovacoes.ver|mcp.aprovar|config.mcp|alcada.aprovar" },
    { value: "/configuracoes/emails", label: "E-mails", perm: "config.email" },
    { value: "/configuracoes/webhooks", label: "Webhooks", perm: "config.webhooks" },
    { value: "/configuracoes/canais-mensagem", label: "Canais de mensagem", perm: "config.canais|config.canais.ver" },
  { value: "/configuracoes/aplicativos", label: "Aplicativos conectados", perm: "" },
    { value: "/configuracoes/gerais", label: "Gerais", perm: "config.gerais" },
  ].filter((i) => !i.perm || can(i.perm));
  return <Tabs className="reveal" items={items} value={items.find((i) => path.startsWith(i.value))?.value ?? items[0]?.value} onChange={(v) => nav({ to: v })} />;
}

export function Head({ titulo, children }: { titulo: string; children?: React.ReactNode }) {
  return (
    <>
      <div className="page-head reveal" data-m14={useModoUI() === "desktop" ? undefined : ""}>
        <div>
          <div className="eyebrow">Configurações</div>
          <h1>{titulo}</h1>
        </div>
        <div className="actions">{children}</div>
      </div>
      <ConfigTabs />
    </>
  );
}

const COLUNAS_LOJAS = "cfg-lojas-colunas";
const COLUNAS_LOJAS_PADRAO = ["nome", "bairro", "cidade", "uf"];

export function Lojas() {
  const toast = useToast();
  const invalidar = useInvalidateAll();
  const { confirm, node } = useConfirm();
  const lojas = useQuery({ queryKey: ["lojas-gestao"], queryFn: () => api.call(api.client.GET("/lojas/gestao")) });
  type Loja = NonNullable<typeof lojas.data>[number];
  const [edit, setEdit] = useState<{ id?: string; versao?: string; nome: string; cnpj: string } | null>(null);
  const [ver, setVer] = useState<Loja | null>(null);
  const [busca, setBusca] = useState("");
  const [colunas, setColunas] = usePrefLocal<string[]>(COLUNAS_LOJAS, COLUNAS_LOJAS_PADRAO, ehListaTexto);
  const me = useMe();
  const qc = useQueryClient();
  const alternarColuna = (chave: string, on: boolean) => {
    const novo = on ? [...colunas, chave] : colunas.filter((k) => k !== chave);
    setColunas(novo);
  };
  const [gerenciar, setGerenciar] = useState(false);
  const [erro, setErro] = useState("");
  const [erros, setErros] = useState<Record<string, string>>({});
  const [ocupado, setOcupado] = useState(false);
  // CNPJ trocado na edição: consulta sozinho e, ao salvar, completa o que está vazio no cadastro da loja
  const consulta = useCnpjAuto({ conhecido: edit?.id ? lojas.data?.find((l) => l.id === edit.id)?.cnpj : undefined });
  const estadoCnpj = consulta.estado(edit?.cnpj ?? "");
  const mantido = avisoEnderecoMantido(edit?.id ? lojas.data?.find((l) => l.id === edit.id)?.logradouro : undefined, estadoCnpj);
  const outraComCnpj = edit?.id && validarCNPJ(edit.cnpj) ? lojas.data?.find((l) => l.id !== edit.id && !!l.cnpj && limparCNPJ(l.cnpj) === limparCNPJ(edit.cnpj)) : undefined;
  const abrir = (e: NonNullable<typeof edit>) => { setErro(""); setErros({}); consulta.esquecer(); setEdit(e); };
  const descarte = useDescarteDaLista(() => setEdit(null));
  const campos = [{key:"nome",label:"Nome"},{key:"cnpj",label:"CNPJ"},{key:"cep",label:"CEP"},{key:"logradouro",label:"Logradouro"},{key:"numero",label:"Número"},{key:"complemento",label:"Complemento"},{key:"bairro",label:"Bairro"},{key:"cidade",label:"Cidade"},{key:"uf",label:"Estado"}] as const;
  async function salvar() {
    if (!edit?.id || ocupado) return;
    setOcupado(true); setErro(""); setErros({});
    try {
      await api.call(api.client.PUT("/lojas/{id}", { params: {path:{id:edit.id}}, body:{nome:edit.nome,cnpj:edit.cnpj,versao:edit.versao} }));
      let aviso = "Loja atualizada.";
      if (estadoCnpj.fase === "achou") {
        try { await completarDadosLoja(edit.id, edit.cnpj, dadosDaReceita(estadoCnpj.dados)); }
        catch { aviso = "Loja atualizada. Complete o endereço em Dados da empresa."; }
      }
      invalidar(); toast(aviso); setEdit(null);
    } catch (e) {
      if (e instanceof ApiError) {
        const acao = acaoConflitoDeEdicao(e);
        if (acao) {
          toast(e.message, "erro", acao);
          return;
        }
      }
      if (e instanceof ApiError && temErrosDeCampo(e)) setErros(e.fields);
      else setErro(msgErroLocal(e, "Não foi possível salvar."));
    }
    finally {setOcupado(false);}
  }
  async function alternar(l: Loja) {
    let outra: Loja | undefined;
    if (l.ativo) {
      const atual = me.data?.loja_atual?.id === l.id;
      if (atual) {
        outra = (lojas.data ?? []).find((x) => x.ativo && x.id !== l.id);
        if (!outra) { setErro("Não é possível inativar a última loja ativa."); return; }
      }
      const aviso = "O histórico e as configurações fiscais serão preservados. Chaves de API e aplicativos conectados presos a esta loja deixam de funcionar até reativá-la.";
      const msg = outra ? `Esta é a loja em que você está. Você será levado para ${outra.nome} antes de inativar. ${aviso}` : aviso;
      if (!(await confirm("Inativar loja?", msg, outra ? "Trocar e inativar" : "Inativar", true))) return;
    } else if (!(await confirm("Reativar loja?", "O histórico e as configurações fiscais serão preservados.", "Reativar"))) return;
    setErro(""); setOcupado(true);
    try {
      if (outra) { await session.trocarLoja(outra.id); await qc.invalidateQueries(); }
      await api.call(api.client.PUT("/lojas/{id}",{params:{path:{id:l.id}},body:{nome:l.nome,ativo:!l.ativo,versao:l.atualizado_em}}));
      invalidar(); toast("Situação da loja atualizada.");
    } catch (e) {
      if (e instanceof ApiError) {
        const acao = acaoConflitoDeEdicao(e);
        if (acao) {
          toast(e.message, "erro", acao);
          return;
        }
      }
      setErro(msgErroLocal(e, "Não foi possível atualizar."));
    } finally {
      setOcupado(false);
    }
  }
  const lista = (lojas.data ?? []).filter(l => `${l.nome} ${l.cnpj ?? ""} ${l.cidade}`.toLocaleLowerCase("pt-BR").includes(busca.toLocaleLowerCase("pt-BR")));
  return <div className="lojas-gestao">
    <Head titulo="Lojas"><button className="btn" onClick={()=>setGerenciar(true)}>Gerenciar colunas</button><button className="btn primary" onClick={()=>abrir({nome:"",cnpj:""})}><Plus className="ic"/>Nova loja</button></Head>
    {node}{descarte.node}
    <Field label="Buscar lojas"><Input value={busca} onChange={e=>setBusca(e.target.value)}/></Field>
    {(erro || lojas.error) && <p role="alert">{erro || "Não foi possível carregar as lojas."}</p>}
    {lojas.isPending ? <Spinner/> : <div className="table-wrap"><TabelaResponsiva rotulo="Lojas" semEnvoltorioDesktop><table><thead><tr>{campos.filter(c=>colunas.includes(c.key)).map(c=><th key={c.key}>{c.label}</th>)}<th>Situação</th><th>Ações</th></tr></thead><tbody>{lista.map(l=><tr key={l.id}>{campos.filter(c=>colunas.includes(c.key)).map(c=><td key={c.key} data-label={c.label}>{(c.key === "cnpj" ? maskCNPJ(l.cnpj ?? "") : l[c.key]) || "—"}</td>)}<td data-label="Situação">{l.ativo ? "Ativa" : "Inativa"}</td><td data-label="Ações"><div className="actions"><button className="btn" onClick={()=>setVer(l)}>Visualizar</button><button className="btn" onClick={()=>abrir({id:l.id,nome:l.nome,cnpj:l.cnpj ?? "",versao:l.atualizado_em})}>Editar</button><AtalhoLogomarca loja={l}/><button className="btn" disabled={ocupado} onClick={()=>alternar(l)}>{l.ativo ? "Inativar" : "Reativar"}</button></div></td></tr>)}</tbody></table></TabelaResponsiva><p>Registros: {lista.length} no total</p></div>}
    <Modal open={gerenciar} onClose={()=>setGerenciar(false)} title="Gerenciar colunas">{campos.map(c=><label className="cfg-row" key={c.key}><input type="checkbox" checked={colunas.includes(c.key)} onChange={e=>alternarColuna(c.key,e.target.checked)}/>{c.label}</label>)}</Modal>
    <Modal open={!!ver} onClose={()=>setVer(null)} title="Visualizar loja">{campos.map(c=><p key={c.key}><b>{c.label}: </b>{ver?.[c.key] || "—"}</p>)}<p>Situação: {ver?.ativo ? "Ativa" : "Inativa"}</p></Modal>
    <Modal open={!!edit && !edit.id} onClose={()=>void descarte.fechar()} title="Nova loja">
      <NovaLoja lojas={lojas.data ?? []} rotuloNome="Nome" rotuloCnpj="CNPJ" rotuloSalvar="Criar loja" aoAvisar={toast} aoCancelar={()=>void descarte.fechar()} aoSujo={descarte.aoSujo}
        aoCriar={(criadas, restantes)=>{ invalidar(); toast(criadas > 1 ? `${criadas} lojas criadas. Você já tem acesso a elas.` : "Loja criada. Você já tem acesso a ela."); if (!restantes) setEdit(null); }}/>
    </Modal>
    <Modal open={!!edit?.id} onClose={()=>setEdit(null)} title="Editar loja" footer={<button className="btn primary" disabled={ocupado || estadoCnpj.fase === "buscando"} onClick={salvar}>Salvar</button>}>
      {erro && <p role="alert">{erro}</p>}
      <Field label="Nome" req error={erros.nome}><Input autoFocus value={edit?.nome ?? ""} onChange={e=>setEdit({...edit!,nome:e.target.value})}/></Field>
      <Field como="div" label="CNPJ" error={erros.cnpj}>
        <Input kind="cpfcnpj" aria-label="CNPJ" className="mono" value={maskCNPJ(edit?.cnpj ?? "")} onChange={e=>{setEdit({...edit!,cnpj:e.target.value});consulta.digitou(e.target.value);}}/>
        <CnpjStatus estado={estadoCnpj} mantido={mantido} onBuscarDeNovo={()=>consulta.consultar(edit?.cnpj ?? "")}/>
      </Field>
      {outraComCnpj && <p className="nl-estado alerta" role="status">Este CNPJ já é o da loja «{outraComCnpj.nome}».</p>}
    </Modal>
  </div>;
}

type GrupoEdit = Schemas["GrupoInput"] & { id?: string; acessoTotal?: boolean };

const grupoParaEditor = (g: Schemas["Grupo"]): GrupoEdit => ({
  id: g.id, nome: g.nome, permissoes: g.permissoes, acessoTotal: g.permissoes.includes("*"), versao: g.atualizado_em, exige_duas_etapas: g.exige_duas_etapas,
  tipo: g.tipo, negadas: g.negadas ?? [], descricao: g.descricao ?? "",
});

// A aba «Pessoas» só carrega quando é aberta (não pesa na tela de grupos nem no pacote da configuração).
const AcessoPessoas = lazy(() => import("./AcessoPessoas").then((m) => ({ default: m.AcessoPessoas })));
// PERM-08: «Limites» também só carrega quando é aberta.
const AcessoLimites = lazy(() => import("./AcessoLimites").then((m) => ({ default: m.AcessoLimites })));
// PERM-17: «Campos» (dados sensíveis), também só quando é aberta.
const AcessoIA = lazy(() => import("./AcessoIA"));
const AcessoCampos = lazy(() => import("./AcessoCampos").then((m) => ({ default: m.AcessoCampos })));
// PERM-24: «Histórico» (rascunho, impacto, publicação e versões da política), também só quando é aberta.
const AcessoHistorico = lazy(() => import("./AcessoPolitica").then((m) => ({ default: m.AcessoHistorico })));
// PERM-23: «Modelos» (catálogo, atualizações, exportar e importar), também só quando é aberta.
const AcessoContexto = lazy(() => import("./AcessoContexto"));
const AcessoSimulador = lazy(() => import("./AcessoSimulador").then((m) => ({ default: m.AcessoSimulador }))); // PERM-29
const AcessoModelos = lazy(() => import("./AcessoModelos").then((m) => ({ default: m.AcessoModelos })));

export function Grupos() {
  const toast = useToast();
  const can = useCan();
  const [avancado, setAvancado] = useState(true);
  const [aba, setAba] = useState<"grupos" | "pessoas" | "limites" | "campos" | "historico" | "modelos" | "simulador" | "contexto" | "ia">("grupos"); // PERM-22, PERM-08, PERM-17 e PERM-24: «Pessoas», «Limites», «Campos» e «Histórico» ficam na mesma rota (sem rota nova)
  const [ver, setVer] = useState<string | null>(null);
  const detalhe = useQuery({ queryKey: ["grupo", ver], enabled: !!ver, queryFn: () => api.call(api.client.GET("/grupos-acesso/{id}", { params: { path: { id: ver! } } })) });
  const grupoExige2fa = detalhe.data?.exige_duas_etapas ?? false; // lido fora do `.map` (o TypeScript perde o estreitamento no callback)
  const qc = useQueryClient();
  const grupos = useQuery({ queryKey: ["grupos"], queryFn: () => api.call(api.client.GET("/grupos-acesso")) });
  const catalogo = useQuery({ queryKey: ["permissoes"], queryFn: () => api.call(api.client.GET("/permissoes")) });
  const { edit, setEdit, alterar } = useEditorVersionado(grupos.data, grupoParaEditor);
  const grupoEditado = grupos.data?.find((g) => g.id === edit?.id);
  // PERM-06: a coluna «Alcance» (escopo de registro) do grupo. O grupo de acesso total enxerga tudo: o servidor recusa (409) e a tela nem pergunta.
  const semAlcance = !!edit?.id && !!edit.acessoTotal;
  const alcance = useAlcanceGrupo(!!edit && !semAlcance, edit?.id);
  const { data: eu } = useMe();
  const confirmar = useConfirm();
  const redefinir = async (u: { id: string; nome: string }) => {
    if (!(await confirmar.confirm(`Redefinir a verificação de ${u.nome}?`, "Ela sai de todos os aparelhos e liga a verificação de novo no próximo acesso. Os códigos de recuperação antigos deixam de valer. Fica registrado no log do sistema.", "Redefinir", true))) return;
    try {
      await duasEtapas.redefinir(u.id);
      qc.invalidateQueries({ queryKey: ["grupo"] });
      qc.invalidateQueries({ queryKey: ["grupos"] });
      toast(`Verificação de ${u.nome} redefinida`);
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível redefinir agora."), "erro");
    }
  };
  const [erro, setErro] = useState("");
  // CF-12: a IA só sugere; a sugestão vai para a seleção da tela e nada é salvo antes do "Salvar grupo".
  const provedores = useQuery({ queryKey: ["ia-provedores"], enabled: !!edit, queryFn: () => api.call(api.client.GET("/ia/provedores")) });
  const iaAtiva = (provedores.data ?? []).some((p) => p.configurado);
  const [cargo, setCargo] = useState("");
  const [sugestao, setSugestao] = useState<Schemas["SugestaoPermissoes"] | null>(null);
  const [sugerindo, setSugerindo] = useState(false);
  const [erroIA, setErroIA] = useState("");
  const comEdit = !!edit;
  useReiniciarAoTrocar([edit?.id, comEdit], () => { setCargo(""); setSugestao(null); setErroIA(""); });
  const sugerir = async () => {
    setErroIA("");
    setSugestao(null);
    setSugerindo(true);
    try {
      setSugestao(await api.call(api.client.POST("/grupos/sugerir-permissoes", { body: { descricao: cargo } })));
    } catch (e) {
      setErroIA(msgErro(e, "Não foi possível obter a sugestão."));
    } finally {
      setSugerindo(false);
    }
  };
  const salvar = async () => {
    if (!edit) return;
    setErro("");
    try {
      let grupoId = edit.id;
      if (edit.id) await api.call(api.client.PUT("/grupos-acesso/{id}", { params: { path: { id: edit.id } }, body: { nome: edit.nome, permissoes: edit.permissoes, versao: edit.versao, exige_duas_etapas: edit.exige_duas_etapas, tipo: edit.tipo, negadas: edit.negadas, descricao: edit.descricao } }));
      else grupoId = (await api.call(api.client.POST("/grupos-acesso", { body: { nome: edit!.nome, permissoes: edit!.permissoes, exige_duas_etapas: edit!.exige_duas_etapas, tipo: edit!.tipo, negadas: edit!.negadas, descricao: edit!.descricao } }))).id;
      qc.invalidateQueries({ queryKey: ["grupos"] });
      qc.invalidateQueries({ queryKey: ["grupo"] });
      qc.invalidateQueries({ queryKey: ["me"] });
      setEdit(null);
      // o alcance é outro recurso: grava depois do grupo, e uma falha dele não desfaz o grupo já salvo
      if (alcance.sujo && grupoId && !semAlcance) {
        try {
          await alcance.salvar(grupoId);
          qc.invalidateQueries({ queryKey: ["escopos-grupo"] });
        } catch (e) {
          toast(msgErroSimples(e, "O grupo foi salvo, mas o alcance não pôde ser salvo agora. Abra o grupo e tente de novo."), "erro");
          return;
        }
      }
      toast("Grupo salvo. As permissões valem imediatamente.");
    } catch (e) {
      if (e instanceof ApiError) {
        const acao = acaoConflitoDeEdicao(e, async () => {
          const grupo = await registroAtualizado(grupos, edit.id);
          if (grupo === undefined) return;
          setEdit(grupo ? grupoParaEditor(grupo) : null);
          setErro("");
        });
        if (acao) {
          toast(e.message, "erro", acao);
          return;
        }
      }
      setErro(msgErro(e, "Não foi possível salvar."));
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar); // ROB-85: o duplo clique não manda dois pedidos
  // PERM-24: o mesmo editor também pode guardar a mudança no rascunho da política (nada muda na empresa até a publicação)
  const noRascunho = async () => {
    if (!edit?.id) return;
    setErro("");
    try {
      await guardarNoRascunho({ grupo_id: edit.id, nome: edit.nome, tipo: edit.tipo, permissoes: edit.permissoes, negadas: edit.negadas ?? [], descricao: edit.descricao ?? undefined, exige_duas_etapas: edit.exige_duas_etapas });
      qc.invalidateQueries({ queryKey: ["politica-rascunho"] });
      setEdit(null);
      setAba("historico");
      toast("Guardado no rascunho. Veja o impacto e publique na aba Histórico.");
    } catch (e) {
      setErro(msgErro(e, "Não foi possível guardar no rascunho."));
    }
  };
  const { executar: executarRascunho, ocupado: ocupadoRascunho } = useAcaoUnica(noRascunho);
  const todas = (catalogo.data ?? []).flatMap((m) => m.itens.map((p) => p.chave));
  const selecionar = (chaves: string[], liberarTodas: boolean) =>
    alterar((g) => g && ({ ...g, permissoes: liberarTodas ? liberar(g.permissoes, chaves.filter(can)) : bloquear(g.permissoes, chaves, todas).permissoes }));
  const toggle = (p: string) => selecionar([p], !inclui(edit?.permissoes ?? [], p));
  return (
    <div className="cf05-grupos">
      <Head titulo="Grupos de acesso">
        <button className="btn primary" onClick={() => setEdit({ nome: "", permissoes: [] })}>
          <Plus className="ic" />
          Novo grupo
        </button>
      </Head>
      {can("config.grupos") && <Tabs className="reveal" items={[{ value: "grupos" as const, label: "Grupos" }, { value: "pessoas" as const, label: "Pessoas" }, { value: "limites" as const, label: "Limites" }, { value: "campos" as const, label: "Campos" }, { value: "modelos" as const, label: "Modelos" }, { value: "contexto" as const, label: "Horário e rede" }, { value: "simulador" as const, label: "Simulador" }, { value: "historico" as const, label: "Histórico" }, { value: "ia" as const, label: "IA" }]} value={aba} onChange={setAba} />}
      {aba === "ia" && can("config.grupos") ? <Suspense fallback={<Spinner />}><AcessoIA /></Suspense> : aba === "pessoas" && can("config.grupos") ? <Suspense fallback={<Spinner />}><AcessoPessoas /></Suspense> : aba === "limites" && can("config.grupos") ? <Suspense fallback={<Spinner />}><AcessoLimites /></Suspense> : aba === "campos" && can("config.grupos") ? <Suspense fallback={<Spinner />}><AcessoCampos /></Suspense> : aba === "historico" && can("config.grupos") ? <Suspense fallback={<Spinner />}><AcessoHistorico /></Suspense> : aba === "modelos" && can("config.grupos") ? <Suspense fallback={<Spinner />}><AcessoModelos /></Suspense> : aba === "contexto" && can("config.grupos") ? <Suspense fallback={<Spinner />}><AcessoContexto grupos={grupos.data ?? []} /></Suspense> : aba === "simulador" && can("config.grupos") ? <Suspense fallback={<Spinner />}><AcessoSimulador /></Suspense> : /* UX-26: sem isto a tabela de grupos ficava vazia, como se a empresa não tivesse grupo */ estadoDaLista(grupos, false) === "erro" ? (
        <ErroCarregar q={grupos} oque="os grupos de acesso" />
      ) : (
        <div className="table-wrap reveal">
          <TabelaResponsiva rotulo="Grupos de acesso" semEnvoltorioDesktop><table>
            <thead>
              <tr>
                <th>Grupo</th>
                <th>Permissões</th><th>Verificação em duas etapas</th><th>Ações</th>
              </tr>
            </thead>
            <tbody>
              {(grupos.data ?? []).map((g) => (
                <tr key={g.id} {...(g.sistema ? {} : linhaClicavel(() => setEdit(grupoParaEditor(g))))} style={{ cursor: g.sistema ? "default" : "pointer" }}>
                  <td className="cell-name">
                    <b>
                      {g.sistema ? (
                        <>
                          <UsersThree className="ic sm" /> {g.nome}
                        </>
                      ) : (
                        <CelulaAbrir aoAbrir={() => setEdit(grupoParaEditor(g))}>
                          <UsersThree className="ic sm" /> {g.nome}
                        </CelulaAbrir>
                      )}
                    </b>
                    {g.sistema && <small>Acesso total · não pode ser alterado</small>}
                  </td>
                  <td className="muted">{g.permissoes.includes("*") ? "Tudo" : `${g.permissoes.length} permissões`}{g.tipo && g.tipo !== "papel" && <span className="ap-chip grupo-tipo-chip" data-testid={`grupo-tipo-${g.nome}`}>{ROTULO_TIPO[g.tipo as TipoGrupo]}</span>}{(g.negadas?.length ?? 0) > 0 && <span className="muted"> · {g.negadas.length} negadas</span>}</td>
                  <td><span className={`dfa-pill ${g.exige_duas_etapas ? "ok" : ""}`}>{g.exige_duas_etapas ? "Exigida" : "Opcional"}</span> <span className="muted num" style={{ marginLeft: 6 }}>{g.com_duas_etapas} de {g.total_usuarios} ativas</span></td>
                  <td><button className="btn" onClick={(e) => { e.stopPropagation(); setVer(g.id); }}>Visualizar</button>{!g.sistema && <button className="btn" onClick={(e) => { e.stopPropagation(); setErro(""); setEdit(grupoParaEditor(g)); }}>Editar</button>}</td>
                </tr>
              ))}
            </tbody>
          </table></TabelaResponsiva>
        </div>
      )}
      <Modal
        open={!!edit}
        onClose={() => setEdit(null)}
        wide
        title={edit?.id ? "Editar grupo" : "Novo grupo de acesso"}
        footer={
          <>
            <button className="btn ghost" onClick={() => setEdit(null)}>
              Cancelar
            </button>
            {edit?.id && !edit.acessoTotal && can("config.grupos") && (
              <button className="btn" onClick={executarRascunho} disabled={ocupadoRascunho} aria-busy={ocupadoRascunho} data-testid="grupo-no-rascunho">
                Salvar no rascunho
              </button>
            )}
            <button className="btn primary" onClick={executar} disabled={ocupado} aria-busy={ocupado}>
              Salvar grupo
            </button>
          </>
        }
      >
        <Field label="Nome" error={erro}>
          <Input autoFocus value={edit?.nome} onChange={(e) => alterar({ ...edit!, nome: e.target.value })} placeholder="Caixa" />
        </Field>
        <div className={`dfa-exige${edit?.exige_duas_etapas ? "" : " off"}`} data-testid="grupo-exige-2fa">
          <div className="dfa-sw-row">
            <div>
              <b>Exigir verificação em duas etapas</b>
              <small>Quem está neste grupo liga a verificação no próximo acesso, antes de entrar. Vale também para conectar agentes pelo OAuth do MCP.</small>
            </div>
            <Switch checked={!!edit?.exige_duas_etapas} onChange={(v) => alterar((g) => g && { ...g, exige_duas_etapas: v })} label="Exigir verificação em duas etapas" />
          </div>
          {edit?.exige_duas_etapas && grupoEditado && grupoEditado.total_usuarios > 0 && (
            <div className="dfa-hint"><b className="num">{grupoEditado.total_usuarios - grupoEditado.com_duas_etapas} de {grupoEditado.total_usuarios}</b> pessoas deste grupo ainda não ligaram.</div>
          )}
        </div>
        <TipoEMatriz
          tipo={(edit?.tipo ?? "papel") as TipoGrupo}
          descricao={edit?.descricao ?? ""}
          permissoes={edit?.permissoes ?? []}
          negadas={edit?.negadas ?? []}
          modulos={catalogo.data ?? []}
          pode={can}
          aoMudar={(p) => alterar((g) => g && { ...g, ...p })}
        />
        <div className={`grupo-acoes-lote${edit?.tipo === "restricao" ? " oculto" : ""}`}>
          <button className="btn" onClick={() => selecionar(todas, true)}>Liberar todas</button>
          <button className="btn" onClick={() => alterar((g) => g && { ...g, permissoes: [] })}>Bloquear todas</button>
          <button className="btn" aria-pressed={!avancado} onClick={() => setAvancado(false)}>Modo básico</button>
          <button className="btn" aria-pressed={avancado} onClick={() => setAvancado(true)}>Modo avançado</button>
        </div>
        <section className="perm-ia" aria-label="Sugerir permissões com IA">
          <h3><Robot className="ic sm" /> Sugerir com IA</h3>
          {!provedores.data ? <ErroOpcoes q={provedores} oque="a configuração da IA" /> : !iaAtiva ? (
            <p className="muted">A IA não está configurada nesta instalação. Peça ao administrador do sistema para cadastrar uma chave; enquanto isso, escolha as permissões à mão.</p>
          ) : (
            <>
              <Field label="Descreva o cargo">
                <Input value={cargo} onChange={(e) => setCargo(e.target.value)} maxLength={1000} placeholder="Caixa da loja: vende e recebe, não mexe em estoque" />
              </Field>
              <button className="btn" disabled={sugerindo || cargo.trim().length < 5} onClick={sugerir}>{sugerindo ? "Pensando…" : "Sugerir permissões"}</button>
              {erroIA && <p role="alert" className="muted">{erroIA}</p>}
              {sugestao && (
                <div className="perm-ia-res" role="status">
                  <p>{sugestao.explicacao}</p>
                  <p className="muted">{sugestao.permissoes.length} permissões sugeridas{sugestao.sem_poder.length > 0 && ` · ${sugestao.sem_poder.length} que você não possui ficaram de fora`}. Revise abaixo e salve: nada é aplicado sozinho.</p>
                  <button className="btn primary" onClick={() => { alterar((g) => g && { ...g, permissoes: sugestao.permissoes }); setSugestao(null); }}>Usar esta sugestão</button>
                </div>
              )}
            </>
          )}
        </section>
        <p className="muted">Você só pode liberar permissões que possui. Salve para aplicar as alterações.</p>
        {semAlcance ? <p className="muted" data-testid="grupo-alcance-total">Este grupo tem acesso total: enxerga todos os registros, então não há alcance para configurar.</p> : <AlcanceDoGrupo a={alcance} />}
        {edit?.acessoTotal && !edit.permissoes.includes("*") && (
          <div className="alert" role="alert">Este grupo tinha acesso total. Sem ele, o grupo deixa de ter acesso a todas as lojas: cada usuário passa a ver só as lojas em que está cadastrado.</div>
        )}
        {/* UX-26: sem isto a lista de permissões sumia calada e «Liberar todas» não liberava nada */}
        <ErroOpcoes q={catalogo} oque="as permissões" />
        {edit?.tipo !== "restricao" && <p className="muted" data-testid="dica-imprimir">Para impedir a impressão, use ⊘ Nega na matriz (vale com o módulo ativo).</p>}
        {edit?.tipo !== "restricao" && (catalogo.data ?? []).map((m) => {
          const chaves = m.itens.map((p) => p.chave);
          // PERM-18b: «.imprimir» nasce do «.ver»: desmarcar aqui não impediria nada. A chave gravada no grupo fica.
          const marcaveis = m.itens.filter((p) => !p.chave.endsWith(".imprimir"));
          const blocos = [
            { nome: "Ver informações", itens: m.itens.filter((p) => p.chave.endsWith(".ver")) },
            { nome: "Criar e editar", itens: m.itens.filter((p) => /\.(criar|editar)$/.test(p.chave)) },
            { nome: "Excluir", itens: m.itens.filter((p) => p.chave.endsWith(".excluir")) },
          ];
          const especiais = marcaveis.filter((p) => !/\.(ver|criar|editar|excluir)$/.test(p.chave));
          return <section key={m.modulo} className="perm-grupo" aria-label={m.modulo}>
            <h3>{m.modulo}</h3>
            <div style={{ display: "flex", gap: 8, flexWrap: "wrap", marginBottom: 12 }}>
              <button className="btn" onClick={() => selecionar(chaves, true)}>Liberar todas em {m.modulo}</button>
              <button className="btn" onClick={() => selecionar(chaves, false)}>Bloquear todas em {m.modulo}</button>
            </div>
            <div className="perm-grid">
              {!avancado && blocos.filter((b) => b.itens.length).map((b) => {
                const selecionadas = b.itens.filter((p) => inclui(edit?.permissoes ?? [], p.chave)).length;
                return <label className="ck" key={b.nome}><input type="checkbox" disabled={!b.itens.some((p) => can(p.chave))} checked={selecionadas === b.itens.length} ref={(el) => { if (el) el.indeterminate = selecionadas > 0 && selecionadas < b.itens.length; }} onChange={(e) => selecionar(b.itens.map((p) => p.chave), e.target.checked)} />{b.nome}</label>;
              })}
              {(avancado ? marcaveis : especiais).map((p) => <label key={p.chave} className="ck">
                <input type="checkbox" disabled={!can(p.chave)} checked={!!inclui(edit?.permissoes ?? [], p.chave)} onChange={() => toggle(p.chave)} /> {p.nome}
              </label>)}
            </div>
          </section>;
        })}
      </Modal>
      <Modal open={!!ver} onClose={() => setVer(null)} wide title="Visualizar grupo" footer={<button className="btn" onClick={() => setVer(null)}>Fechar</button>}>
        {detalhe.isPending ? <Spinner /> : detalhe.error ? <p role="alert">Não foi possível carregar o grupo.</p> : detalhe.data && <>
          <h3>{detalhe.data.nome}</h3>
          <p>Grupo master: {detalhe.data.sistema ? "Sim · acesso total" : "Não"}</p>
          <p>Verificação em duas etapas: <span className={`dfa-pill ${detalhe.data.exige_duas_etapas ? "ok" : ""}`}>{detalhe.data.exige_duas_etapas ? "Exigida" : "Opcional"}</span></p>
          <p>Cadastrado por: {detalhe.data.criado_por ?? "Não registrado"}</p>
          <p>Cadastrado em: {dataHoraBR(detalhe.data.criado_em)}</p>
          <p>Modificado em: {detalhe.data.atualizado_em ? dataHoraBR(detalhe.data.atualizado_em) : "Sem alterações registradas"}</p>
          <h3>Usuários do grupo ({detalhe.data.usuarios.length})</h3>
          {detalhe.data.usuarios.map((u) => <div key={u.id} style={{ overflowWrap: "anywhere", marginBlock: 12 }}><b>{u.nome}</b><div>{u.email}</div>
            <div className="dfa-acoes" style={{ marginTop: 4 }}>
              <span className={`dfa-pill ${u.duas_etapas ? "ok" : grupoExige2fa ? "warn" : ""}`} title={u.duas_etapas && u.duas_etapas_em ? `Ligada em ${dataHoraBR(u.duas_etapas_em)} · ${u.codigos_restantes} códigos sem uso` : undefined} data-testid="grupo-usuario-2fa">{u.duas_etapas ? "Ligada" : grupoExige2fa ? "Pendente" : "Desligada"}</span>
              {u.duas_etapas && u.id !== eu?.user_id && <button className="btn sm" onClick={() => redefinir(u)} data-testid="grupo-redefinir-2fa">Redefinir</button>}
            </div>
            {u.funcionario_id && can("cadastros.funcionarios.ver") && <Link className="btn" to="/cadastros/funcionarios/$id" params={{ id: u.funcionario_id }}>Visualizar funcionário</Link>}</div>)}
          {!detalhe.data.usuarios.length && <p>Nenhum usuário neste grupo.</p>}
          {!detalhe.data.sistema && <button className="btn" onClick={() => { const g = detalhe.data; if (!g) return; setVer(null); setErro(""); setEdit(grupoParaEditor({ ...g, atualizado_em: g.atualizado_em ?? g.criado_em })); }}>Editar grupo</button>}
        </>}
      </Modal>
      {confirmar.node}
    </div>
  );
}

export function ChavesAPI() {
  const toast = useToast();
  const qc = useQueryClient();
  const { confirm, node } = useConfirm();
  const chaves = useQuery({ queryKey: ["chaves-api"], queryFn: () => api.call(api.client.GET("/chaves-api")) });
  const [nova, setNova] = useState<{ nome: string; escrita: boolean; automacao?: boolean; ips?: string } | null>(null);
  const [criada, setCriada] = useState<Schemas["ChaveAPI"] | null>(null);
  const [copiar, copiado] = useCopiar();
  const [erro, setErro] = useState("");
  const criar = async () => {
    setErro("");
    try {
      const ips = (nova!.ips ?? "").split(/[\s,;]+/).filter(Boolean); // PERM-30: lista de IPs da chave; vazia = qualquer IP
      const k = await api.call(api.client.POST("/chaves-api", { body: { nome: nova!.nome, escopos: nova!.automacao ? ["automacao"] : nova!.escrita ? ["mcp:read", "mcp:write"] : ["mcp:read"], ips } }));
      qc.invalidateQueries({ queryKey: ["chaves-api"] });
      setNova(null);
      setCriada(k);
    } catch (e) {
      setErro(msgErro(e, "Não foi possível criar."));
    }
  };
  const { executar, ocupado } = useAcaoUnica(criar); // ROB-85: o duplo clique não manda dois pedidos
  const avisarFalha = useAvisarFalha();
  // ROB-86: a API recusar (409, 403, rede) mostra o aviso; antes a chave seguia valendo e nada dizia isso.
  const revogar = avisarFalha(async (k: { id: string; nome: string }) => {
    if (!(await confirm(`Revogar “${k.nome}”?`, "Agentes usando esta chave perdem o acesso na hora.", "Revogar", true))) return;
    await api.call(api.client.DELETE("/chaves-api/{id}", { params: { path: { id: k.id } } }));
    qc.invalidateQueries({ queryKey: ["chaves-api"] });
    toast("Chave revogada");
  }, "Não foi possível revogar a chave.");
  const url = `${location.origin}/mcp`;
  return (
    <>
      <Head titulo="Chaves de API (MCP)">
        <button className="btn primary" onClick={() => setNova({ nome: "", escrita: false })} data-testid="nova-chave">
          <Plus className="ic" />
          Nova chave
        </button>
      </Head>
      <div className="fsec reveal info-mcp">
        <Robot className="ic" style={{ width: 22, height: 22, color: "var(--accent)" }} />
        <div>
          <b>Conecte agentes de IA (Claude, ChatGPT e outros) ao seu ERP</b>
          <p className="muted">
            Endereço do servidor MCP: <code>{url}</code>. Use uma chave abaixo como <code>Authorization: Bearer</code>. Cada chave só enxerga os dados desta empresa, e tudo o que o agente fizer aparece no histórico dos cadastros.
          </p>
        </div>
      </div>
      {/* UX-26: sem isto a tabela ficava vazia, sem o «Nenhuma chave ainda» nem as chaves */}
      {estadoDaLista(chaves, false) === "erro" ? (
        <ErroCarregar q={chaves} oque="as chaves de API" />
      ) : (
        <div className="table-wrap reveal">
          <TabelaResponsiva rotulo="Chaves de API" semEnvoltorioDesktop><table>
            <thead>
              <tr>
                <th>Nome</th>
                <th>Prefixo</th>
                <th>Permissões</th>
                <th>Último uso</th>
                <ThAcoes />
              </tr>
            </thead>
            <tbody>
              {chaves.isLoading && (
                <tr>
                  <td colSpan={5}>
                    <Spinner />
                  </td>
                </tr>
              )}
              {chaves.data?.length === 0 && (
                <tr>
                  <td colSpan={5}>
                    <Empty title="Nenhuma chave ainda" text="Crie uma chave para conectar um agente de IA." />
                  </td>
                </tr>
              )}
              {chaves.data?.map((k) => (
                <tr key={k.id}>
                  <td className="cell-name">
                    <b>{k.nome}</b>
                    {k.revogada && <small>Revogada</small>}
                  </td>
                  <td className="mono muted">nk_{k.prefixo}_…</td>
                  <td>{k.escopos.includes("automacao") ? <span className="status s-draft">Automação</span> : k.escopos.includes("mcp:write") ? <span className="status s-vencer">Leitura e escrita</span> : <span className="status s-info">Só leitura</span>}
                    {!!k.ips?.length && <small className="muted" data-testid="chave-ips-lista" style={{ display: "block", marginTop: 4 }}>Só de {k.ips.join(", ")}</small>}
                  </td>
                  <td className="muted num">{k.ultimo_uso ? dataHoraBR(k.ultimo_uso) : "Nunca"}</td>
                  <td className="r">
                    {!k.revogada && (
                      <button
                        className="icon-btn rm"
                        aria-label={`Revogar a chave ${k.nome}`}
                        onClick={() => revogar(k)}
                      >
                        <Trash className="ic" />
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table></TabelaResponsiva>
        </div>
      )}
      <Modal open={!!nova} onClose={() => setNova(null)} title="Nova chave de API" footer={<button className="btn primary" onClick={executar} disabled={ocupado} aria-busy={ocupado}>Criar chave</button>}>
        <Field label="Nome" error={erro} hint="Para você saber qual agente usa esta chave.">
          <Input autoFocus value={nova?.nome} onChange={(e) => setNova({ ...nova!, nome: e.target.value })} placeholder="Claude do escritório" />
        </Field>
        <label className="ck" style={{ marginTop: 12 }}>
          <input type="checkbox" checked={!!nova?.escrita && !nova?.automacao} disabled={!!nova?.automacao} onChange={(e) => setNova({ ...nova!, escrita: e.target.checked })} /> Permitir que o agente crie e altere cadastros
        </label>
        <label className="ck ck-toque" style={{ marginTop: 12 }}>
          <input type="checkbox" checked={!!nova?.automacao} onChange={(e) => setNova({ ...nova!, automacao: e.target.checked })} data-testid="chave-automacao" /> Chave para automação (Zapier, Make, n8n)
        </label>
        <Field label="IPs permitidos (opcional)" hint="Um por linha ou separados por vírgula; aceita faixas como 203.0.113.0/24. Vazio: a chave não tem lista própria. Com o controle novo de Configurações ativo na empresa, a chave não segue o horário nem a rede de quem a criou; sem ele, o horário e os IPs permitidos dessa pessoa também valem para a chave.">
          <Input value={nova?.ips ?? ""} onChange={(e) => setNova({ ...nova!, ips: e.target.value })} placeholder="203.0.113.7, 198.51.100.0/24" data-testid="chave-ips" inputMode="text" autoCapitalize="none" autoCorrect="off" spellCheck={false} />
        </Field>
        <small className="ck-dica muted">Só assina os eventos que você escolher: a plataforma recebe os dados desses eventos, e a chave não abre mais nada do ERP.</small>
      </Modal>
      <Modal open={!!criada} onClose={() => setCriada(null)} title="Chave criada" footer={<button className="btn primary" onClick={() => setCriada(null)}>Pronto, guardei</button>}>
        <p className="muted" style={{ marginTop: 0 }}>
          <ShieldCheck className="ic sm" /> Copie agora: por segurança ela não aparece de novo.
        </p>
        <div className="secret">
          <code data-testid="chave-criada">{criada?.chave}</code>
          <button
            className="icon-btn"
            aria-label="Copiar"
            onClick={() => copiar(criada?.chave ?? "", { ok: "Chave copiada", falha: "Não consegui copiar. Selecione a chave e copie com Ctrl+C." })}
          >
            <IconSwap on={copiado} a={<Copy className="ic" />} b={<Check className="ic" />} />
          </button>
        </div>
      </Modal>
      {node}
    </>
  );
}

const MODOS_NUMERACAO = [
  { valor: "unico", titulo: "Uma sequência só", texto: "Todas as lojas seguem a mesma numeração." },
  { valor: "loja", titulo: "Por loja", texto: "Cada loja tem a sua própria numeração." },
  { valor: "cnpj", titulo: "Por CNPJ", texto: "Lojas com o mesmo CNPJ dividem a numeração." },
] as const;

export function Numeracoes() {
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const [valores, setValores] = useState<Record<string, number>>({});
  const { data, isPending, error } = useQuery({ refetchOnWindowFocus: (query) => !query.state.data?.registros.some((r) => valores[r.tipo] !== undefined && valores[r.tipo] !== r.ultimo), queryKey: ["config-numeracoes"], queryFn: () => api.call(api.client.GET("/config/numeracoes")) });
  const [erros, setErros] = useState<Record<string, string>>({});
  const irParaErro = useIrParaErro();
  useEffect(() => {
    if (data) setValores(Object.fromEntries(data.registros.map((r) => [r.tipo, r.ultimo])));
  }, [data]);
  if (isPending) return <><Head titulo="Numerações" /><Spinner /></>;
  if (error || !data) return <><Head titulo="Numerações" /><Empty title="Não foi possível abrir as numerações" text={msgErroLocal(error, "Tente de novo.")} /></>;

  const alterados = data.registros.filter((r) => r.editavel && valores[r.tipo] !== undefined && valores[r.tipo] !== r.ultimo);
  const grupos = [...new Set(data.registros.map((r) => r.grupo))];
  const escopoDoc = data.modo === "unico" ? "O número vale para todas as lojas." : data.modo === "cnpj" ? "O número vale para as lojas do mesmo CNPJ (loja sem CNPJ tem o seu)." : "O número vale só para a loja atual.";

  async function trocarModo(modo: (typeof MODOS_NUMERACAO)[number]["valor"]) {
    if (!data || modo === data.modo || !data.pode_trocar_modo) return;
    if (!(await confirm("Trocar o modo da numeração?", "Depois do primeiro documento numerado o modo não pode mais ser trocado.", "Trocar"))) return;
    try {
      await api.call(api.client.PUT("/config/numeracoes/modo", { body: { modo, versao: data.atualizado_em } }));
      await qc.invalidateQueries({ queryKey: ["config-numeracoes"] });
      toast("Modo da numeração salvo");
    } catch (e) {
      toast(msgErroLocal(e, "Não foi possível trocar o modo."), "erro", acaoDoConflito(e));
    }
  }
  async function salvar() {
    setErros({});
    try {
      await api.call(api.client.PUT("/config/numeracoes", { body: { versao: data?.atualizado_em, ultimos: alterados.map((r) => ({ tipo: r.tipo, ultimo: valores[r.tipo] })) } }));
      await qc.invalidateQueries({ queryKey: ["config-numeracoes"] });
      for (const k of ["vendas-numeracao", "numeracao", "fin-numeracao"]) qc.invalidateQueries({ queryKey: [k] });
      toast("Numerações salvas");
    } catch (e) {
      if (e instanceof ApiError) {
        setErros(e.fields);
        if (temErrosDeCampo(e)) irParaErro();
      }
      toast(msgErro(e, "Não foi possível salvar."), "erro", acaoDoConflito(e));
    }
  }

  return (
    <>
      <Head titulo="Numerações" />
      {node}
      <div className="form-body" style={{ maxWidth: 980 }}>
        <section className="fsec">
          <header>
            <h2>Escolha como as lojas compartilham a numeração</h2>
            <p>Vale para documentos e lançamentos; os cadastros são sempre da empresa inteira.</p>
          </header>
          <div role="radiogroup" aria-label="Modo da numeração" {...radiosTeclado(true)} style={{ display: "grid", gap: 12, gridTemplateColumns: "repeat(auto-fit, minmax(220px, 1fr))" }}>
            {MODOS_NUMERACAO.map((m) => (
              <button
                key={m.valor}
                type="button"
                role="radio"
                aria-checked={data.modo === m.valor}
                disabled={!data.pode_trocar_modo && data.modo !== m.valor}
                onClick={() => trocarModo(m.valor)}
                style={{ textAlign: "left", minHeight: 44, padding: "12px 14px", borderRadius: 10, border: data.modo === m.valor ? "2px solid var(--accent)" : "1px solid var(--border)", background: "var(--surface)", color: "inherit", cursor: data.pode_trocar_modo ? "pointer" : "default", opacity: !data.pode_trocar_modo && data.modo !== m.valor ? 0.55 : 1 }}
              >
                <b style={{ display: "block" }}>{m.titulo}</b>
                <small>{m.texto}</small>
              </button>
            ))}
          </div>
          {data.modo_travado && <p role="note" style={{ marginTop: 12, fontSize: 12.5 }}>{data.modo_motivo}</p>}
          {!data.modo_travado && !data.pode_trocar_modo && <p role="note" style={{ marginTop: 12, fontSize: 12.5 }}>Você não tem permissão para trocar o modo.</p>}
        </section>
        <section className="fsec">
          <header>
            <h2>Defina o último número de cada registro</h2>
            <p>Documentos: {escopoDoc} O próximo documento sai com o número seguinte. NF-e, NFC-e e NFS-e ficam em Fiscal.</p>
          </header>
          {grupos.map((g) => (
            <div key={g} style={{ marginBottom: 14 }}>
              <h3 style={{ fontSize: 13, margin: "0 0 8px" }}>{g}{g === "Cadastros" ? " — valem para a empresa inteira" : ""}</h3>
              <div className="fgrid" style={{ gridTemplateColumns: "repeat(auto-fill, minmax(220px, 1fr))" }}>
                {data.registros.filter((r) => r.grupo === g).map((r) => (
                  <Field key={r.tipo} label={r.nome} error={erros[r.tipo]} hint={`${r.descricao} Próximo · ${(valores[r.tipo] ?? r.ultimo) + 1}`}>
                    <Input
                      className="num"
                      inputMode="numeric"
                      disabled={!r.editavel}
                      value={valores[r.tipo] ?? r.ultimo}
                      onChange={(e) => setValores({ ...valores, [r.tipo]: Number(digits(e.target.value)) || 0 })}
                      aria-label={`Último número de ${r.nome.toLowerCase()}`}
                    />
                  </Field>
                ))}
              </div>
            </div>
          ))}
          <div style={{ display: "flex", gap: 8, flexWrap: "wrap", justifyContent: "flex-end" }}>
            <button className="btn" type="button" disabled={!alterados.length} onClick={() => { setValores(Object.fromEntries(data.registros.map((r) => [r.tipo, r.ultimo]))); setErros({}); }}>Cancelar</button>
            <button className="btn primary" type="button" disabled={!alterados.length} onClick={salvar}>Salvar configurações</button>
          </div>
        </section>
      </div>
    </>
  );
}

type ConfigEmail = Schemas["ConfigEmailEmpresa"];
type FormEmail = {
  versao?: string; modo: "sistema" | "proprio"; host: string; porta: string; seguranca: "starttls" | "tls" | "nenhuma"; usuario: string; senha: string; remetente_email: string; remetente_nome: string };

const SEGURANCAS = [
  { value: "starttls", label: "STARTTLS (porta 587)" },
  { value: "tls", label: "TLS (porta 465)" },
  { value: "nenhuma", label: "Nenhuma (só para testes)" },
];

function doServidor(c: ConfigEmail): FormEmail {
  return { versao: c.atualizado_em, modo: c.modo, host: c.host, porta: String(c.porta), seguranca: c.seguranca as FormEmail["seguranca"], usuario: c.usuario, senha: "", remetente_email: c.remetente_email, remetente_nome: c.remetente_nome };
}

/** `semCabecalho`: dentro de «Configurar o Nitrous» (ONB-03), sem o título e as abas de Configurações. */
export function ConfigEmails({ semCabecalho }: { semCabecalho?: boolean } = {}) {
  const toast = useToast();
  const qc = useQueryClient();
  const me = useMe();
  const { confirm, node } = useConfirm();
  const cfg = useQuery({ queryKey: ["config-emails"], queryFn: () => api.call(api.client.GET("/config/emails")) });
  const tr = useQuery({ queryKey: ["config-emails-transporte"], queryFn: () => api.call(api.client.GET("/config/emails/transporte")) });
  const [externo, setExterno] = useState<"gmail" | "outlook" | null | undefined>(undefined);
  const [nomeRem, setNomeRem] = useState<string | null>(null);
  const [f, setF] = useState<FormEmail | null>(null);
  const [erros, setErros] = useState<Record<string, string>>({});
  const irParaErro = useIrParaErro();
  const [aviso, setAviso] = useState<{ ok: boolean; texto: string } | null>(null);
  const [ocupado, setOcupado] = useState(false);
  const form = f ?? (cfg.data ? doServidor(cfg.data) : null);
  const mudar = (parte: Partial<FormEmail>) => {
    if (!form) return;
    setF({ ...form, ...parte });
    setAviso(null);
  };
  const corpo = (x: FormEmail) => ({
    modo: x.modo,
    host: x.host.trim(),
    porta: Number(x.porta) || 0,
    seguranca: x.seguranca,
    usuario: x.usuario.trim(),
    senha: x.senha,
    remetente_email: x.remetente_email.trim(),
    remetente_nome: x.remetente_nome.trim(),
  });
  const falha = (e: unknown, padrao: string) => {
    if (e instanceof ApiError && temErrosDeCampo(e)) {
      setErros(e.fields);
      irParaErro();
    } else setAviso({ ok: false, texto: msgErroLocal(e, padrao) });
  };
  const salvar = async () => {
    if (!form) return;
    setErros({});
    setAviso(null);
    setOcupado(true);
    try {
      const novo = await api.call(api.client.PUT("/config/emails", { body: { ...corpo(form), versao: form.versao } }));
      qc.setQueryData(["config-emails"], novo);
      await qc.invalidateQueries({ queryKey: ["config-emails-transporte"] });
      setExterno(undefined);
      setF(null);
      toast(novo.modo === "proprio" ? "Pronto: os e-mails da empresa agora saem pelo seu servidor." : "Pronto: os e-mails saem pelo servidor do sistema.");
    } catch (e) {
      if (e instanceof ApiError) {
        const acao = acaoConflitoDeEdicao(e);
        if (acao) {
          toast(e.message, "erro", acao);
          return;
        }
      }
      falha(e, "Não foi possível salvar.");
    } finally {
      setOcupado(false);
    }
  };
  const testar = async () => {
    if (!form) return;
    const destino = me.data?.email ?? "o seu e-mail";
    const por = form.modo === "proprio" ? "o servidor que você preencheu (nada é salvo)" : "o servidor do sistema";
    if (!(await confirm("Enviar e-mail de teste?", `Vamos enviar um e-mail de teste para ${destino}, usando ${por}.`, "Enviar teste"))) return;
    setErros({});
    setAviso(null);
    setOcupado(true);
    try {
      const r = await api.call(api.client.POST("/config/emails/testar", { body: corpo(form) }));
      setAviso({ ok: true, texto: `E-mail de teste enviado para ${r.destinatario}. Confira a caixa de entrada.` });
    } catch (e) {
      falha(e, "Não foi possível enviar o teste.");
    } finally {
      setOcupado(false);
    }
  };
  const doTransporte = tr.data?.transporte === "gmail" || tr.data?.transporte === "outlook" ? tr.data.transporte : null;
  const ext = externo === undefined ? doTransporte : externo;
  const contaExt = ext ? tr.data?.contas.find((c) => c.provedor === ext) : undefined;
  const nomeExt = nomeRem ?? tr.data?.remetente_nome ?? "";
  const nomeProv = ext === "outlook" ? "Outlook" : "Gmail";
  const subtituloConta = (p: "gmail" | "outlook") => {
    const c = tr.data?.contas.find((x) => x.provedor === p);
    return c?.email || (c?.disponivel === false ? "Ainda não habilitado neste servidor" : "Conectar na Central de integrações");
  };
  const salvarExterno = async () => {
    if (!ext) return;
    setErros({});
    setAviso(null);
    setOcupado(true);
    try {
      const novo = await api.call(api.client.PUT("/config/emails/transporte", { body: { transporte: ext, remetente_nome: nomeExt.trim() } }));
      qc.setQueryData(["config-emails-transporte"], novo);
      // a escolha desliga o SMTP próprio e muda a versão dele: sem reler, o próximo «Salvar» do formulário daria conflito de edição
      await qc.invalidateQueries({ queryKey: ["config-emails"] });
      setF(null);
      setExterno(undefined);
      setNomeRem(null);
      toast(`Pronto: os e-mails da empresa agora saem pelo ${nomeProv}.`);
    } catch (e) {
      falha(e, "Não foi possível salvar.");
    } finally {
      setOcupado(false);
    }
  };
  const testarExterno = async () => {
    if (!ext) return;
    const destino = me.data?.email ?? "o seu e-mail";
    if (!(await confirm("Enviar e-mail de teste?", `Vamos enviar um e-mail de teste para ${destino}, pela conta do ${nomeProv} conectada.`, "Enviar teste"))) return;
    setAviso(null);
    setOcupado(true);
    try {
      const r = await api.call(api.client.POST("/config/emails/transporte/testar", { body: { transporte: ext } }));
      setAviso({ ok: true, texto: `E-mail de teste enviado de ${r.remetente} para ${r.destinatario}. Confira a caixa de entrada.` });
      await qc.invalidateQueries({ queryKey: ["config-emails-transporte"] });
    } catch (e) {
      falha(e, "Não foi possível enviar o teste.");
      await qc.invalidateQueries({ queryKey: ["config-emails-transporte"] });
    } finally {
      setOcupado(false);
    }
  };
  const proprio = form?.modo === "proprio" && !ext;
  return (
    <>
      {!semCabecalho && <Head titulo="E-mails" />}
      {node}
      {cfg.isPending || !form ? (
        cfg.error ? (
          <p role="alert" className="note warn">
            Não foi possível carregar a configuração de e-mails.
          </p>
        ) : (
          <Spinner />
        )
      ) : (
        <div className="form-body" style={{ maxWidth: 860 }}>
          <section className="fsec reveal">
            <header>
              <h2>Por onde saem os e-mails</h2>
              <p>Orçamentos, cobranças, notas e links que o sistema envia aos seus clientes.</p>
            </header>
            <div className="type-pick" style={{ gridTemplateColumns: "repeat(auto-fit, minmax(190px, 1fr))", maxWidth: 900, marginBottom: 0 }} role="radiogroup" aria-label="Enviar e-mails por" {...radiosTeclado()}>
              <button type="button" role="radio" aria-checked={!ext && !proprio} data-testid="email-modo-sistema" onClick={() => { setExterno(null); mudar({ modo: "sistema" }); }}>
                <Envelope className="ic" />
                <b>Servidor do sistema</b>
                <small>Nada para configurar</small>
              </button>
              <button type="button" role="radio" aria-checked={proprio} data-testid="email-modo-proprio" onClick={() => { setExterno(null); mudar({ modo: "proprio" }); }}>
                <EnvelopeSimple className="ic" />
                <b>Servidor próprio (SMTP)</b>
                <small>Saem pelo seu provedor, com o seu endereço</small>
              </button>
              <button type="button" role="radio" aria-checked={ext === "gmail"} data-testid="email-modo-gmail" onClick={() => setExterno("gmail")}>
                <EnvelopeSimple className="ic" />
                <b>Gmail</b>
                <small>{subtituloConta("gmail")}</small>
              </button>
              <button type="button" role="radio" aria-checked={ext === "outlook"} data-testid="email-modo-outlook" onClick={() => setExterno("outlook")}>
                <EnvelopeSimple className="ic" />
                <b>Outlook</b>
                <small>{subtituloConta("outlook")}</small>
              </button>
            </div>
          </section>
          {proprio && (
            <section className="fsec reveal" style={{ marginTop: 16 }}>
              <header>
                <h2>Seu servidor de e-mail</h2>
                <p>Peça estes dados ao seu provedor (Gmail, Outlook, Locaweb…). A senha fica guardada cifrada e nunca é mostrada de novo.</p>
              </header>
              <div className="fgrid g4">
                <Field label="Servidor" req span={2} error={erros.host}>
                  <Input data-testid="email-host" value={form.host} onChange={(e) => mudar({ host: e.target.value })} placeholder="smtp.seuprovedor.com.br" autoComplete="off" />
                </Field>
                <Field label="Porta" req error={erros.porta}>
                  <Input data-testid="email-porta" inputMode="numeric" value={form.porta} onChange={(e) => mudar({ porta: digits(e.target.value) })} />
                </Field>
                <Field label="Segurança" req error={erros.seguranca}>
                  <Select data-testid="email-seguranca" options={SEGURANCAS} value={form.seguranca} onChange={(e) => mudar({ seguranca: e.target.value as FormEmail["seguranca"] })} />
                </Field>
                <Field label="Usuário" span={2} error={erros.usuario} hint="Deixe em branco se o servidor não pede login.">
                  <Input data-testid="email-usuario" value={form.usuario} onChange={(e) => mudar({ usuario: e.target.value })} autoComplete="off" />
                </Field>
                <Field label="Senha" span={2} error={erros.senha} hint={cfg.data?.tem_senha ? "Há uma senha guardada. Deixe em branco para mantê-la." : undefined}>
                  <SenhaInput data-testid="email-senha" value={form.senha} onChange={(e) => mudar({ senha: e.target.value })} placeholder={cfg.data?.tem_senha ? "••••••••" : ""} autoComplete="new-password" />
                </Field>
                <Field label="E-mail do remetente" req span={2} error={erros.remetente_email}>
                  <Input data-testid="email-remetente" kind="email" type="email" value={form.remetente_email} onChange={(e) => mudar({ remetente_email: e.target.value })} placeholder="contato@suaempresa.com.br" />
                </Field>
                <Field label="Nome do remetente" span={2} error={erros.remetente_nome}>
                  <Input data-testid="email-remetente-nome" value={form.remetente_nome} onChange={(e) => mudar({ remetente_nome: e.target.value })} placeholder="Sua Empresa" />
                </Field>
              </div>
              <p className="note" style={{ marginTop: 14 }}>
                Se o seu servidor falhar, o e-mail não é reenviado pelo servidor do sistema: você vê o motivo e tenta de novo. E-mails de segurança (como redefinir a senha) saem sempre pelo servidor do sistema.
              </p>
            </section>
          )}
          {ext && (
            <section className="fsec reveal" style={{ marginTop: 16 }} data-testid="email-externo">
              <header>
                <h2>Conta do {nomeProv}</h2>
                <p>Os e-mails saem do endereço da conta conectada. O Nitrous só envia: não lê nem apaga nada da sua caixa.</p>
              </header>
              {!contaExt?.conexao_id ? (
                <p className="note warn" role="status" data-testid="email-externo-sem-conta">
                  {contaExt?.disponivel === false ? `A conexão com o ${nomeProv} ainda não foi habilitada neste servidor.` : `Conecte a conta do ${nomeProv} na Central de integrações para usá-la aqui.`}{" "}
                  <Link to={"/configuracoes/integracoes" as never} search={{ app: ext } as never} data-testid="email-externo-conectar">Abrir a Central de integrações</Link>
                </p>
              ) : (
                <>
                  <p data-testid="email-externo-conta">
                    <b>{contaExt.email}</b> · {contaExt.estado === "conectada" ? "Conectada" : contaExt.estado === "reconectar" ? "Precisa reconectar" : "Com erro"}
                  </p>
                  {contaExt.erro && (
                    <p role="alert" className="note warn">
                      {contaExt.erro}
                    </p>
                  )}
                  <div className="fgrid g4">
                    <Field label="Nome do remetente" span={2} error={erros.remetente_nome} hint="Aparece ao lado do endereço. Opcional.">
                      <Input data-testid="email-externo-nome" value={nomeExt} maxLength={120} onChange={(e) => setNomeRem(e.target.value)} placeholder="Sua Empresa" />
                    </Field>
                  </div>
                </>
              )}
              <p className="note" style={{ marginTop: 14 }}>
                Se o {nomeProv} falhar (autorização revogada, limite diário de envio), o e-mail não é reenviado pelo servidor do sistema: você vê o motivo e recebe um aviso no sino.
              </p>
            </section>
          )}
          {tr.error && (
            <p role="alert" className="note warn" style={{ marginTop: 16 }}>
              {msgErro(tr.error, "Não foi possível carregar as contas do Gmail e do Outlook.")}
            </p>
          )}
          {aviso && (
            <p role={aviso.ok ? "status" : "alert"} className={aviso.ok ? "note" : "note warn"} data-testid="email-aviso" style={{ marginTop: 16 }}>
              {aviso.texto}
            </p>
          )}
          <div style={{ marginTop: 16, display: "flex", gap: 8, flexWrap: "wrap" }}>
            <button className="btn" data-testid="email-testar" disabled={ocupado || (!!ext && !contaExt?.conexao_id)} onClick={ext ? testarExterno : testar}>
              Enviar e-mail de teste
            </button>
            <button className="btn primary" data-testid="email-salvar" disabled={ocupado || (!!ext && !contaExt?.conexao_id)} onClick={ext ? salvarExterno : salvar}>
              Salvar
            </button>
          </div>
        </div>
      )}
    </>
  );
}
