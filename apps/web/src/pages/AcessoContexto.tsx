import type { Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { ROTULOS_ACESSO } from "../lib/auditoria-rotulos";
import { msgErro } from "../lib/erro";
import { api, useMe } from "../lib/session";
import { CorpoDaLista } from "../ui/CorpoDaLista";
import { ErroOpcoes } from "../ui/ErroCarregar";
import { Button, Field, Input, Select, Switch, useConfirm, useToast } from "../ui/ui";
import { useAcaoUnica } from "../ui/useAcaoUnica";
import { GRADE_SEMPRE, GradeHorarios } from "./cadastros/GradeHorarios";
import { useAcoesAcesso } from "./useAcoesAcesso";
import "./GrupoMatriz.css";
import "./AcessoPolitica.css";
import { usePerguntaNoCelular } from "./secoesNoCelular";

export default function AcessoContexto({ grupos }: { grupos: Schemas["Grupo"][] }) {
  const [id, setId] = useState("");
  const regra = useQuery({
    queryKey: ["contexto-grupo", id], enabled: !!id,
    queryFn: () => api.call(api.client.GET("/acesso/grupos/{id}/contexto", { params: { path: { id } } })),
  });
  const opcoes = grupos.filter((g) => !g.permissoes.includes("*")).map((g) => ({ value: g.id, label: g.nome }));
  return (
    <div className="acesso-politica pol-contexto" data-testid="acesso-contexto">
      <Field label="Grupo de acesso">
        <Select value={id} onChange={(e) => setId(e.target.value)} options={opcoes} placeholder="Selecione um grupo" data-testid="ctx-grupo" />
      </Field>
      {id && <CorpoDaLista q={regra} oque="as regras do grupo">
        {regra.data && <Regra key={id} dados={regra.data} />}
      </CorpoDaLista>}
      <Redes />
    </div>
  );
}

function Regra({ dados }: { dados: Schemas["ContextoDoGrupo"] }) {
  const qc = useQueryClient();
  const toast = useToast();
  const { catalogo, acoes } = useAcoesAcesso();
  const [regra, setRegra] = useState(dados.contexto);
  const [erro, setErro] = useState("");
  const selecionadas = regra.acoes ?? [];
  const pergunta = usePerguntaNoCelular();
  const mudar = (parcial: Partial<typeof regra>) => setRegra((r) => ({ ...r, ...parcial }));
  const salvar = useAcaoUnica(async () => {
    const alcance = dados.em_vigor ? "vale imediatamente" : "vale quando as permissões de Configurações estiverem ativas";
    if (!(await pergunta.perguntar("Alterar as regras deste grupo?", `A regra de horário, rede e agentes das pessoas do grupo ${dados.grupo} ${alcance}.`, "Alterar regras"))) return;
    try {
      setErro("");
      const atual = await api.call(api.client.PUT("/acesso/grupos/{id}/contexto", { params: { path: { id: dados.grupo_id } }, body: regra }));
      qc.setQueryData(["contexto-grupo", dados.grupo_id], atual);
      setRegra(atual.contexto);
      toast("Regras de acesso salvas.");
    } catch (e) {
      const mensagem = msgErro(e, "Não foi possível salvar as regras.");
      setErro(mensagem);
      toast(mensagem, "erro");
    }
  });
  return (
    <section className="pol-cartao" data-testid="ctx-regra">
      {pergunta.node}
      <h3>{dados.grupo}</h3>
      {!dados.em_vigor && <p className="muted">As regras ficam salvas. Só entram em vigor quando as permissões de Configurações estiverem ativas.</p>}
      <div className="pol-opcao">
        <Switch label="Somente Modo vendedor" checked={!!regra.apps?.includes("campo")} onChange={(v) => mudar({ apps: v ? ["campo"] : [] })} />
        Somente Modo vendedor em toda a sessão
      </div>
      <Field label="Rede permitida">
        <Select options={[{ value: "todas", label: "Qualquer rede" }, { value: "empresa", label: "Redes conhecidas da empresa" }, { value: "loja", label: "Redes da loja atual" }]}
          data-testid="ctx-rede"
          value={regra.so_rede_loja ? "loja" : regra.so_redes_conhecidas ? "empresa" : "todas"}
          onChange={(e) => mudar({ so_rede_loja: e.target.value === "loja", so_redes_conhecidas: e.target.value === "empresa" })} />
      </Field>
      <div className="pol-opcao">
        <Switch label="Bloquear agentes MCP" checked={!!regra.nega_canais?.includes("mcp")} onChange={(v) => mudar({ nega_canais: v ? ["mcp"] : [] })} />
        Bloquear agentes MCP
      </div>
      <details>
        <summary data-testid="ctx-horarios">Horários de acesso</summary>
        <p className="muted">A grade individual substitui a do papel. Uma restrição de horário continua aplicável mesmo para quem tem grade própria.</p>
        <GradeHorarios value={regra.grade || GRADE_SEMPRE} onChange={(g) => mudar({ grade: g === GRADE_SEMPRE ? undefined : g })} />
      </details>
      <Field label="Aplicar horário, rede e bloqueio de agentes apenas a estas ações">
        <Select options={acoes.filter((a) => !selecionadas.includes(a.value))} value="" placeholder={selecionadas.length ? "Acrescentar outra ação" : "Todas as ações"}
          onChange={(e) => { if (e.target.value) mudar({ acoes: [...selecionadas, e.target.value] }); }} />
      </Field>
      <ErroOpcoes q={catalogo} oque="as ações" />
      {selecionadas.map((a) => <div className="pol-opcao" key={a}>
        <span>{acoes.find((x) => x.value === a)?.label ?? a}</span>
        <button className="btn" onClick={() => mudar({ acoes: selecionadas.filter((x) => x !== a) })}>Remover</button>
      </div>)}
      {erro && <p className="pol-aviso" role="alert">{erro}</p>}
      <div className="ap-acoes"><Button className="primary" carregando={salvar.ocupado} onClick={salvar.executar} data-testid="ctx-salvar">Salvar regras de acesso</Button></div>
    </section>
  );
}

function Redes() {
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const me = useMe();
  const redes = useQuery({ queryKey: ["redes-conhecidas"], queryFn: () => api.call(api.client.GET("/acesso/redes")) });
  const [nome, setNome] = useState("");
  const [ips, setIps] = useState("");
  const [loja, setLoja] = useState("");
  const [erro, setErro] = useState("");
  const lojas = me.data?.lojas ?? [];
  const criar = useAcaoUnica(async () => {
    try {
      setErro("");
      const cidrs = ips.trim().split(/[,;\s]+/).filter(Boolean);
      await api.call(api.client.POST("/acesso/redes", { body: { nome: nome.trim(), cidrs, loja_id: loja || undefined } }));
      setNome("");
      setIps("");
      await redes.refetch();
      toast(`${ROTULOS_ACESSO.criada}.`);
    } catch (e) {
      const mensagem = msgErro(e, "Não foi possível cadastrar a rede.");
      setErro(mensagem);
      toast(mensagem, "erro");
    }
  });
  const excluir = useAcaoUnica(async (r: Schemas["RedeConhecida"]) => {
    if (!(await confirm("Excluir rede?", `Quem depende de «${r.nome}» pode perder o acesso imediatamente.`, "Excluir", true))) return;
    try {
      await api.call(api.client.DELETE("/acesso/redes/{id}", { params: { path: { id: r.id } } }));
      await redes.refetch();
      toast(`${ROTULOS_ACESSO.excluida}.`);
    } catch (e) {
      toast(msgErro(e, "Não foi possível excluir a rede."), "erro");
    }
  });
  return (
    <section className="pol-cartao" data-testid="ctx-redes">
      {node}
      <h3>Redes conhecidas</h3>
      <p className="muted">Redes sem loja aplicam-se à empresa. Redes vinculadas a uma loja aplicam-se apenas a ela. Seu IP atual é {me.data?.ip_atual || "desconhecido"}.</p>
      <CorpoDaLista q={redes} oque="as redes conhecidas" vazio={!redes.data?.length && <p>Nenhuma rede cadastrada. Adicione uma antes de restringir o acesso por rede.</p>}>
        {redes.data?.map((r) => <div key={r.id} className="pol-versao-topo" data-testid={`ctx-rede-${r.nome}`}>
          <b>{r.nome}</b>
          <span>{r.loja_id ? lojas.find((l) => l.id === r.loja_id)?.nome ?? "Outra loja" : "Empresa"} · {r.cidrs.join(", ")}</span>
          <button className="btn" disabled={excluir.ocupado} onClick={() => excluir.executar(r)} aria-label={`Excluir rede ${r.nome}`}>Excluir</button>
        </div>)}
      </CorpoDaLista>
      <Field label="Nome da rede"><Input value={nome} maxLength={80} onChange={(e) => setNome(e.target.value)} placeholder="Escritório" data-testid="ctx-rede-nome" /></Field>
      <Field label="IPs ou redes separados por vírgula"><Input value={ips} onChange={(e) => setIps(e.target.value)} placeholder="192.0.2.10, 192.0.2.0/24" data-testid="ctx-rede-ips" /></Field>
      <Field label="Loja da rede">
        <Select options={lojas.map((l) => ({ value: l.id, label: l.nome }))} placeholder="Empresa inteira" value={loja} onChange={(e) => setLoja(e.target.value)} />
      </Field>
      {erro && <p role="alert" className="pol-aviso">{erro}</p>}
      <div className="ap-acoes"><Button carregando={criar.ocupado} onClick={criar.executar} data-testid="ctx-rede-criar">Cadastrar rede</Button></div>
    </section>
  );
}
