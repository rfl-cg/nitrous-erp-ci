import { ArrowLeft, MapPin, Plus, UploadSimple, Users } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useParams } from "@tanstack/react-router";
import { useEffect, useState } from "react";
import type { Schemas } from "@nitrous/api-client";
import { ApiError } from "@nitrous/api-client";
import { colecao, escopoDe, type Escopo } from "../../lib/offline/armazem";
import { avisarFalhaDaSubida } from "../../lib/offline/envio";
import { novoId } from "../../lib/id";
import { filaCampo, type ItemFila } from "../../lib/offline/fila";
import { useRede } from "../../lib/offline/rede";
import { api, useCan, useMe } from "../../lib/session";
import { Mapa } from "../../ui/Mapa";
import { Empty, Spinner, useToast } from "../../ui/ui";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { subirFilaDoCampo, useFila } from "./fila-campo";
import { LeadsConfig } from "./LeadsConfig";
import { ORIGENS, ProspeccaoDetalhe } from "./ProspeccaoDetalhe";
import { ProspeccaoNova } from "./ProspeccaoNova";
import "./prospeccao.css";
import { ComMicrofone } from "../../ui/Microfone";

type Entrada = Schemas["ProspeccaoInput"];
type Prospect = Schemas["Prospeccao"];
type Filtros = { sem_telefone: boolean; nunca_visitado: boolean; sem_dono: boolean; minhas: boolean };
const semFiltros: Filtros = { sem_telefone: false, nunca_visitado: false, sem_dono: false, minhas: false };
const filtros = [["minhas", "Minhas"], ["sem_telefone", "Sem telefone"], ["nunca_visitado", "Nunca visitado"], ["sem_dono", "Sem vendedor"]] as const;

function cache<T>(e?: Escopo) {
  return e ? colecao<T>("meta", e) : undefined;
}

async function carregarProspecs(e: Escopo | undefined, arquivadas: boolean) {
  const local = cache<Prospect[]>(e);
  try {
    const carregar = (page: number) => api.call(api.client.GET("/campo/prospeccoes", { params: { query: { arquivadas, page, per_page: 500 } } }));
    const primeira = await carregar(1);
    const itens = primeira.items;
    for (let page = 2; itens.length < primeira.total; page++) {
      const proxima = await carregar(page);
      if (!proxima.items.length) break;
      itens.push(...proxima.items);
    }
    if (!arquivadas) await local?.gravar("prospeccoes", itens);
    return itens;
  } catch (erro) {
    if (!arquivadas && !(erro instanceof ApiError)) {
      const salvo = await local?.ler("prospeccoes");
      if (salvo) return salvo;
    }
    throw erro;
  }
}

export function CampoProspeccao() {
  return <Prospeccao />;
}

export function GestaoProspeccao() {
  return <Prospeccao gestor />;
}

function Prospeccao({ gestor = false }: { gestor?: boolean }) {
  const { id } = useParams({ strict: false }) as { id?: string };
  const { data: me } = useMe();
  const escopo = me ? escopoDe(me) : undefined;
  const can = useCan();
  const podeVer = can("prospeccao.ver");
  const podeEditar = can("prospeccao.editar");
  const admin = can("*");
  const nav = useNavigate();
  const toast = useToast();
  const qc = useQueryClient();
  const rede = useRede();
  const fila = useFila(gestor ? undefined : escopo);
  const pendentes = fila.filter((item) => item.tipo === "prospeccao");
  const [aba, setAba] = useState<"mapa" | "lista">(gestor ? "lista" : "mapa");
  const [novo, setNovo] = useState(false);
  const [revisao, setRevisao] = useState<ItemFila>();
  const [arquivadas, setArquivadas] = useState(false);
  const [filtro, setFiltro] = useState<Filtros>(semFiltros);
  const [busca, setBusca] = useState("");
  const [bairro, setBairro] = useState("");
  const [origem, setOrigem] = useState("");
  const [leads, setLeads] = useState(false);
  const [limite, setLimite] = useState(30);
  const rota = gestor ? "/cadastros/prospeccao" : "/campo/prospeccao";
  const ir = (id?: string) => void nav({ to: id ? `${rota}/${id}` : rota });
  const chave = ["prospeccao", escopo?.user_id, escopo?.loja_id];
  const lista = useQuery({
    queryKey: [...chave, arquivadas],
    enabled: podeVer && (!gestor || admin),
    queryFn: () => carregarProspecs(escopo, arquivadas),
    networkMode: "always",
    retry: false,
  });
  const config = useQuery({
    queryKey: ["prospeccao-mapa", escopo?.user_id, escopo?.loja_id],
    enabled: podeVer && (!gestor || admin),
    networkMode: "always",
    retry: false,
    queryFn: async () => {
      const local = cache<Schemas["MapaProspeccao"]>(escopo);
      try {
        const mapa = await api.call(api.client.GET("/campo/prospeccoes/mapa"));
        await local?.gravar("prospeccao-mapa", mapa);
        return mapa;
      } catch (erro) {
        if (!(erro instanceof ApiError)) {
          const salvo = await local?.ler("prospeccao-mapa");
          if (salvo) return salvo;
        }
        throw erro;
      }
    },
  });
  useEffect(() => {
    if (rede.online) void qc.invalidateQueries({ queryKey: ["prospeccao"] });
  }, [rede.online, pendentes.length, qc]);

  const filtroTexto = busca.trim().toLocaleLowerCase("pt-BR");
  const itens = lista.data ?? [];
  const bairros = [...new Set(itens.map((p) => p.bairro).filter(Boolean))].sort((a, b) => a.localeCompare(b, "pt-BR"));
  const visiveis = itens.filter((p) =>
    (!bairro || p.bairro === bairro) && (!origem || p.origem === origem) && (!filtro.sem_telefone || !p.telefone) &&
    (!filtro.nunca_visitado || !p.visitado_em) && (!filtro.sem_dono || !p.vendedor_id) &&
    (!filtro.minhas || p.vendedor_id === me?.funcionario_id) &&
    (!filtroTexto || [p.nome, p.endereco, p.telefone, p.bairro, p.email, p.cidade].some((x) => x.toLocaleLowerCase("pt-BR").includes(filtroTexto))));
  const limpar = () => { setFiltro(semFiltros); setBairro(""); setOrigem(""); setBusca(""); setLimite(30); };

  async function salvar(input: Entrada) {
    if (!escopo) return;
    if (gestor) {
      await api.call(api.client.POST("/campo/prospeccoes", { body: input }));
    } else {
      const motor = filaCampo(escopo);
      if (revisao) {
        // chave nova porque o corpo mudou: a resposta do envio antigo não pode apagar a correção
        await motor.atualizar(revisao.id, { corpo: input, idempotency_key: novoId(), estado: "pendente", erro: undefined, dados: undefined, proxima_em: 0 });
      } else {
        await motor.enfileirar({ tipo: "prospeccao", metodo: "POST", caminho: "/campo/prospeccoes", corpo: input, idempotency_key: input.id });
      }
      // melhor-esforço: só pede ao navegador que não apague a fila do aparelho; o item já foi gravado acima e, recusado, continua guardado
      void navigator.storage?.persist?.().catch(() => {});
      if (rede.online) void subirFilaDoCampo(escopo).catch((x) => avisarFalhaDaSubida(x, toast)); // ROB-104
    }
    toast(gestor ? "Prospecção cadastrada." : "Prospecção salva no aparelho para sincronizar.");
    setNovo(false);
    setRevisao(undefined);
    void qc.invalidateQueries({ queryKey: ["prospeccao"] });
  }

  if (!me) return <div className="cp-centro"><Spinner /></div>;
  if (!podeVer || (gestor && !admin)) return <Empty icon={<MapPin className="ic lg" />} title="Sem acesso à prospecção" />;
  const abrir = (itemId: string) => { setNovo(false); setRevisao(undefined); ir(itemId); };
  const contar = visiveis.length;
  const podeAlterar = podeEditar && !arquivadas;

  return <section className={gestor ? "ps-gestao" : "cp-pg ps-campo"} data-testid="prospeccao">
    {novo ? <ProspeccaoNova mapa={config.data} online={rede.online} inicial={revisao?.corpo as Entrada | undefined} aoSalvar={salvar} aoFechar={() => { setNovo(false); setRevisao(undefined); }} aoAbrir={abrir} />
      : id ? <>
        <Link className="btn ps-voltar" to={rota}><ArrowLeft className="ic" /> Prospecção</Link>
        <ProspeccaoDetalhe key={id} id={id} base={rota} inicial={itens.find((p) => p.id === id)} pendente={pendentes.some((item) => (item.corpo as Entrada).id === id)} admin={admin && gestor} online={rede.online} podeEditar={podeEditar}
          podeConverter={can("cadastros.clientes.criar") && can("cadastros.clientes.ver")} aoFechar={() => ir()} />
      </> : <>
        <div className="ps-topo">
          <div><h2>Prospecção</h2><p className="cp-nota">Mapa coletivo · Todas as lojas</p></div>
          <div className="ps-acoes">
            {gestor && admin && <button className="btn" type="button" onClick={() => setLeads(true)} data-testid="leads-abrir"><Users className="ic" /> Entrada de leads</button>}
            {gestor && admin && <Link className="btn" to="/cadastros/prospeccao/importar" data-testid="leads-importar"><UploadSimple className="ic" /> Importar planilha</Link>}
            {podeAlterar && <button className="btn primary" type="button" onClick={() => setNovo(true)}><Plus className="ic" /> Nova prospecção</button>}
          </div>
        </div>
        <div className="ps-filtros" aria-label="Filtros da prospecção" role="group">
          <button className="btn" type="button" onClick={limpar} aria-pressed={!bairro && !origem && !busca && !Object.values(filtro).some(Boolean)}>Todas</button>
          {filtros.map(([key, label]) => <button className="btn" key={key} type="button" aria-pressed={filtro[key]} onClick={() => { setFiltro({ ...filtro, [key]: !filtro[key] }); setLimite(30); }}>{label}</button>)}
          <select className="in" aria-label="Bairro" value={bairro} onChange={(e) => { setBairro(e.target.value); setLimite(30); }}>
            <option value="">Bairro</option>
            {bairros.map((nome) => <option key={nome}>{nome}</option>)}
          </select>
          <select className="in" aria-label="Origem" value={origem} onChange={(e) => { setOrigem(e.target.value); setLimite(30); }}>
            <option value="">Origem</option>
            {Object.entries(ORIGENS).map(([valor, rotulo]) => <option key={valor} value={valor}>{rotulo}</option>)}
          </select>
          {gestor && admin && <button className="btn" type="button" aria-pressed={arquivadas} onClick={() => setArquivadas(!arquivadas)}>Sem interesse</button>}
        </div>
        {gestor && <ComMicrofone aoTexto={(t) => { setBusca(t); setLimite(30); }}><input className="in" aria-label="Buscar prospecção" placeholder="Nome, rua, telefone, e-mail ou cidade" value={busca} onChange={(e) => { setBusca(e.target.value); setLimite(30); }} /></ComMicrofone>}
        <div className="ps-topo">
          <div className="seg" role="group" aria-label="Visualização">
            <button type="button" onClick={() => setAba("mapa")} aria-pressed={aba === "mapa"}>Mapa</button>
            <button type="button" onClick={() => setAba("lista")} aria-pressed={aba === "lista"}>Lista</button>
          </div>
          <span role="status">{contar} {contar === 1 ? "prospecção" : "prospecções"}</span>
        </div>
        {pendentes.map((item) => <div key={item.id} className="cp-card ps-pendente">
          <b>{(item.corpo as Entrada).nome}</b>
          <span>{item.estado === "revisao" ? item.erro : "Salva no aparelho · aguardando sincronização"}</span>
          {item.estado === "revisao" && podeAlterar && <button type="button" className="btn" onClick={() => { setRevisao(item); setNovo(true); }}>Revisar cadastro</button>}
        </div>)}
        {lista.isPending ? <div className="cp-centro"><Spinner /></div> : lista.isError
          ? <Empty title="Prospecções indisponíveis" text="Conecte-se para atualizar o mapa coletivo." action={<button type="button" className="btn" onClick={() => void lista.refetch()}>Tentar novamente</button>} />
          : <>
            {aba === "mapa" && rede.online && <ErroOpcoes q={config} oque="o mapa" />}
            {aba === "mapa" && <Mapa pinos={visiveis.filter((p) => p.lat !== 0 || p.lng !== 0).map((p) => ({ lat: p.lat, lng: p.lng, id: p.id, titulo: p.nome, tom: p.visitado_em ? "feito" : "novo" }))} trajeto={false}
              tilesUrl={config.data?.tiles_url ?? ""} pmtilesUrl={config.data?.pmtiles_url} atribuicao={config.data?.atribuicao ?? ""} altura={gestor ? 390 : 300} rotulo="Mapa coletivo de prospecção" aoTocarPino={abrir} />}
            {contar === 0 && <Empty title="Nenhuma prospecção encontrada" />}
            {contar > 0 && <ul className="ps-lista">
              {visiveis.slice(0, limite).map((p) => <li key={p.id}><Link className="cp-card ps-item" to={`${rota}/${p.id}`}>
                <MapPin className="ic" />
                <span><b>{p.nome}</b><small>{[p.endereco, p.bairro, p.cidade && `${p.cidade}${p.uf ? `/${p.uf}` : ""}`].filter(Boolean).join(" · ") || (p.origem === "campo" ? "Ver no mapa" : ORIGENS[p.origem] ?? p.origem)}</small><small>{p.origem !== "campo" && `${ORIGENS[p.origem] ?? p.origem} · `}{p.loja} · {p.vendedor || "Sem vendedor"}</small></span>
                <small>{p.visitado_em ? "Visitada" : "Nunca visitada"}</small>
              </Link></li>)}
            </ul>}
            {contar > limite && <button type="button" className="btn" onClick={() => setLimite(limite + 30)}>Mostrar mais</button>}
          </>}
      </>}
    {gestor && admin && <LeadsConfig aberto={leads} aoFechar={() => setLeads(false)} />}
  </section>;
}
