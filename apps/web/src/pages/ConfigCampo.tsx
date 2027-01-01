import { msgErroSimples } from "../lib/erro";
import { acaoDoConflito } from "../lib/versao-edicao";
import "./config-campo.css";
import { type Schemas } from "@nitrous/api-client";
import { Eye, MagnifyingGlass } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useEffect, useMemo, useState } from "react";
import { api, useCan } from "../lib/session";
import { Spinner, Switch, useToast } from "../ui/ui";
import { AvisoAtualizar, ErroCarregar, ErroOpcoes, estadoDaLista, opcoesFalharam } from "../ui/ErroCarregar";
import { Head } from "./Configuracoes";
import { ComMicrofone } from "../ui/Microfone";
import { SemSalvarNoCelular } from "./secoesNoCelular";

/**
 * Configurações › Vendas em campo › Estoque no catálogo do vendedor (VC-03). O vendedor só vê produto com saldo na loja ou de grupo
 * marcado «mostrar mesmo sem estoque»; dono e administração veem tudo. Usa `GET/PUT /campo/config` (VC-01).
 */
export function ConfigCampo() {
  const toast = useToast();
  const qc = useQueryClient();
  const nav = useNavigate();
  const can = useCan();
  const podeEditar = can("vendas.auxiliares.editar");
  const config = useQuery({ queryKey: ["campo-config"], queryFn: () => api.call(api.client.GET("/campo/config")) });
  // quem configura vê o catálogo inteiro: as contagens por grupo vêm daí
  const todos = useQuery({ queryKey: ["campo", "config-todos"], queryFn: () => api.call(api.client.GET("/campo/catalogo", { params: { query: { per_page: 1 } } })) });
  const comoVendedor = useQuery({ queryKey: ["campo", "config-vendedor"], queryFn: () => api.call(api.client.GET("/campo/catalogo", { params: { query: { per_page: 1, como_vendedor: true } } })) });
  const [filtrar, setFiltrar] = useState(true);
  const [liberados, setLiberados] = useState<Set<string>>(new Set());
  const [busca, setBusca] = useState("");
  const [salvando, setSalvando] = useState(false);
  const [original, setOriginal] = useState<Schemas["ConfigCampo"]>();
  const [alterado, setAlterado] = useState(false);
  useEffect(() => {
    if (config.data && !alterado) {
      setOriginal(config.data);
      setFiltrar(config.data.filtrar_estoque);
      setLiberados(new Set(config.data.grupos_sem_estoque));
    }
  }, [config.data, alterado]);

  const grupos = useMemo(() => (todos.data?.grupos ?? []).filter((g) => g.id), [todos.data]);
  const semGrupo = (todos.data?.grupos ?? []).find((g) => !g.id);
  const visiveis = grupos.filter((g) => !busca.trim() || g.nome.toLowerCase().includes(busca.trim().toLowerCase()));
  const mudou = !!original && (original.filtrar_estoque !== filtrar || original.grupos_sem_estoque.length !== liberados.size || original.grupos_sem_estoque.some((id) => !liberados.has(id)));

  const alternar = (id: string, v: boolean) => {
    setAlterado(true);
    setLiberados((s) => {
      const n = new Set(s);
      if (v) n.add(id);
      else n.delete(id);
      return n;
    });
  };
  const descartar = () => setAlterado(false);
  const salvar = async () => {
    setSalvando(true);
    try {
      await api.call(api.client.PUT("/campo/config", { body: { filtrar_estoque: filtrar, grupos_sem_estoque: [...liberados], versao: original?.atualizado_em } }));
      await Promise.all([qc.invalidateQueries({ queryKey: ["campo-config"] }), qc.invalidateQueries({ queryKey: ["campo"] })]);
      setAlterado(false);
      toast("Configuração salva.");
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível salvar."), "erro", acaoDoConflito(e, async () => {
        await config.refetch();
        setAlterado(false);
      }));
    } finally {
      setSalvando(false);
    }
  };

  const total = todos.data?.total;
  const vendedor = comoVendedor.data?.total;

  return (
    <div className="cfg-campo" data-testid="config-campo">
      <Head titulo="Estoque no catálogo do vendedor">
        {podeEditar && (
          <>
            <button className="btn" onClick={descartar} disabled={!mudou || salvando}>Descartar</button>
            <button className="btn primary" onClick={() => void salvar()} disabled={!mudou || salvando} data-testid="config-campo-salvar">Salvar</button>
          </>
        )}
      </Head>
      <SemSalvarNoCelular sujo={mudou} />
      <AvisoAtualizar q={config} />
      {estadoDaLista(config, false) === "erro" ? (
        <ErroCarregar q={config} oque="a configuração do Modo vendedor" />
      ) : estadoDaLista(todos, false) === "erro" ? (
        <ErroCarregar q={todos} oque="o catálogo" />
      ) : config.isPending || todos.isPending ? (
        <Spinner />
      ) : (
        <div className="cfg-campo-cols">
          <div className="cfg-campo-esq">
            <div className="cfg-campo-painel">
              <div className="cfg-campo-sw">
                <div>
                  <b>O vendedor só vê produto com estoque</b>
                  <small>Produtos sem estoque não aparecem no catálogo, exceto se o grupo estiver marcado abaixo. Dono e administrador veem todos.</small>
                </div>
                <Switch checked={filtrar} onChange={(valor) => { setAlterado(true); setFiltrar(valor); }} label="O vendedor só vê produto com estoque" />
              </div>
            </div>
            <label className="cfg-campo-busca">
              <MagnifyingGlass className="ic" />
              <ComMicrofone aoTexto={setBusca}>
                <input type="search" placeholder="Buscar grupo" aria-label="Buscar grupo" value={busca} onChange={(e) => setBusca(e.target.value)} />
              </ComMicrofone>
            </label>
            <div className={`cfg-campo-tab ${filtrar ? "" : "off"}`} role="table" aria-label="Grupos de produtos">
              <div className="cfg-campo-th" role="row"><span>Grupo de produtos</span><span className="r">Produtos</span><span className="r">Exibir mesmo sem estoque</span></div>
              {visiveis.map((g) => (
                <div className="cfg-campo-tr" role="row" key={g.id} data-testid="config-campo-grupo">
                  <span>{g.nome}</span>
                  <span className="r num">{g.quantidade}</span>
                  <span className="sw2">
                    <small>{liberados.has(g.id!) ? "aparece sem estoque" : "oculto sem estoque"}</small>
                    <Switch checked={liberados.has(g.id!)} onChange={(v) => alternar(g.id!, v)} label={`Exibir ${g.nome} mesmo sem estoque`} />
                  </span>
                </div>
              ))}
              {!visiveis.length && <p className="cfg-campo-vazio">{grupos.length ? "Nenhum grupo com esse nome." : "Nenhum grupo de produtos com itens."}</p>}
              {semGrupo && !busca && (
                <div className="cfg-campo-tr cfg-campo-nota" role="row">
                  <span>Sem grupo</span>
                  <span className="r num">{semGrupo.quantidade}</span>
                  <span className="sw2"><small>só com estoque</small></span>
                </div>
              )}
            </div>
            {!podeEditar && <p className="muted">Você pode consultar esta configuração, mas somente quem edita as configurações de vendas altera.</p>}
          </div>
          <div className="cfg-campo-dir">
            <div className="cfg-campo-painel">
              <h4>Visibilidade por perfil</h4>
              <dl>
                <div><dt>Vendedor</dt><dd>{filtrar ? "com estoque + grupos marcados" : "tudo"}</dd></div>
                <div><dt>Dono e admin</dt><dd>tudo</dd></div>
                <div><dt>Catálogo para o cliente</dt><dd>igual ao vendedor</dd></div>
              </dl>
            </div>
            <div className="cfg-campo-painel">
              <h4>Conferir</h4>
              {/* UX-26: sem isto a conta ficava em «Calculando…» para sempre */}
              {opcoesFalharam(comoVendedor) ? (
                <ErroOpcoes q={comoVendedor} oque="quantos produtos o vendedor vê" />
              ) : (
                <p data-testid="config-campo-conta">
                  {total !== undefined && vendedor !== undefined ? (
                    <>Dos <b className="num">{total}</b> produtos, o vendedor vê <b className="num">{vendedor}</b> com a configuração salva ({total - vendedor} ficam ocultos).{mudou && " Salve para atualizar o resultado."}</>
                  ) : (
                    "Calculando…"
                  )}
                </p>
              )}
              <button className="btn" onClick={() => nav({ to: "/campo", search: { como: "vendedor" } as never })} data-testid="config-campo-como">
                <Eye className="ic" />Ver o catálogo como vendedor
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
