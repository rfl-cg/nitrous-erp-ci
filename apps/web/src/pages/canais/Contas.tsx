import { msgErro } from "../../lib/erro";
import { ArrowRight, ArrowsClockwise, Globe, Info, Lock, Plug, Plus, Warning } from "@phosphor-icons/react";
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import { api, useCan } from "../../lib/session";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { Button, Empty, Field, Input, Modal, Select, Spinner, useConfirm, useToast, ThAcoes } from "../../ui/ui";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio } from "../../ui/ErroCarregar";
import { OQUE } from "../../lib/nomes-apoio";
import { SO_AVISA } from "../../lib/query-client";
import { diaHoraBR } from "../../lib/format";
import { haTempoNunca } from "../../lib/datas";
import { type Atividade, type Conta, AGUARDA_CREDENCIAIS, CANAIS, CanaisPagina, ENDERECO_LOJA, MarcaCanal, NOME_CANAL, SITUACAO_CONTA, Selo, ehLojaPropria, emCanal, useCanaisDisponiveis, useContas, usePrivacidadeCanais } from "./comum";
import { DrawerPedido } from "./PedidoDrawer";
import { useLojas } from "../../lib/listas-apoio";

// CV-06: aba «Canais». Contas conectadas, conectar por OAuth (retorno em /canais?conexao=ok|erro), atividade e falhas com a ação de cada uma.

/** Ao voltar do canal, a API redireciona para /canais?conexao=ok|erro&mensagem=…; vira um aviso e a barra de endereço volta ao normal. */
function useRetornoConexao() {
  const toast = useToast();
  const nav = useNavigate();
  const qc = useQueryClient();
  const busca = useSearch({ strict: false }) as { conexao?: string; mensagem?: string };
  const feito = useRef(false);
  useEffect(() => {
    if (feito.current || !busca.conexao) return;
    feito.current = true;
    if (busca.conexao === "ok") toast(busca.mensagem || "Conta conectada. Os anúncios e pedidos começam a ser importados em instantes.");
    else toast(busca.mensagem || "Não foi possível conectar a conta. Tente novamente.");
    qc.invalidateQueries({ queryKey: ["canais"] });
    nav({ to: "/canais", replace: true });
  }, [busca.conexao, busca.mensagem, nav, qc, toast]);
}

export function ConectarModal({ aberto, onClose, conta }: { aberto: boolean; onClose: () => void; conta?: Conta }) {
  const toast = useToast();
  // SO_AVISA: a janela monta depois da tela (a tela espera o «quem sou eu») e as consultas dela já podem ter falhado; observar não as refaz
  // e apaga o erro que a faixa vai mostrar. Quem refaz é o «Tentar de novo» da faixa (lote 35, `SO_AVISA`).
  const lojas = useLojas(SO_AVISA);
  const [loja, setLoja] = useState("");
  const [apelido, setApelido] = useState("");
  const [dominio, setDominio] = useState("");
  const [indo, setIndo] = useState(false);
  const [escolhido, setCanal] = useState("ml");
  const canal = conta?.canal ?? escolhido;
  const disponiveis = useCanaisDisponiveis(SO_AVISA);
  const lista = (lojas.data ?? []).filter((l) => l.ativo);
  const lojaId = loja || conta?.loja_id || lista[0]?.id || "";
  async function continuar() {
    setIndo(true);
    try {
      const r = await api.call(api.client.POST("/canais/contas/iniciar", { body: { canal, loja_id: lojaId, apelido: apelido.trim() || undefined, dominio: ENDERECO_LOJA[canal] ? dominio.trim() : undefined } }));
      window.location.assign(r.url); // o vendedor autoriza no site do canal e volta para /canais
    } catch (e) {
      toast(msgErro(e));
      setIndo(false);
    }
  }
  return (
    <Modal
      open={aberto}
      onClose={onClose}
      title={conta ? "Reconectar a conta" : "Conectar uma conta de canal"}
      footer={
        <>
          <button className="btn ghost" onClick={onClose}>Cancelar</button>
          <Button className="primary" carregando={indo} disabled={!lojaId || (!!ENDERECO_LOJA[canal] && !dominio.trim())} onClick={continuar} data-testid="conectar-continuar">
            Continuar {emCanal(canal)} <ArrowRight className="ic" />
          </Button>
        </>
      }
    >
      <div className="cv-form">
        <ErroApoio consultas={[[lojas, OQUE.lojas], [disponiveis, OQUE.canaisDisponiveis]]} />
        <p className="cv-muted">Você será direcionado ao site do canal para autorizar o Nitrous. Nenhuma senha é informada aqui.</p>
        <div className="cv-canais-esc" role="group" aria-label="Canal">
          {CANAIS.map((c) => {
            const ligado = !disponiveis.data || disponiveis.data.some((d) => d.canal === c);
            const ativo = canal === c;
            return (
              <button key={c} className={`chip ${ativo ? "on" : ""}`} aria-pressed={ativo} disabled={!ligado || (!!conta && !ativo)} type="button" onClick={() => setCanal(c)} data-testid={`conectar-canal-${c}`}
                title={ligado ? undefined : "Este canal ainda não está ativado neste servidor"}>
                <MarcaCanal canal={c} pequena />{NOME_CANAL[c]}{ligado ? "" : " · em breve"}
              </button>
            );
          })}
        </div>
        <Field label="Loja do Nitrous que esta conta atende" hint="Uma conta atende uma loja: o saldo enviado ao canal e a nota fiscal são dessa loja.">
          <Select value={lojaId} onChange={(e) => setLoja(e.target.value)} options={lista.map((l) => ({ value: l.id, label: l.nome }))} disabled={!!conta} aria-label="Loja" data-testid="conectar-loja" />
        </Field>
        {ENDERECO_LOJA[canal] && (
          <Field label={ENDERECO_LOJA[canal].rotulo} hint={ENDERECO_LOJA[canal].dica}>
            <Input value={dominio} onChange={(e) => setDominio(e.target.value)} maxLength={120} autoComplete="off" inputMode="url" autoCapitalize="none" spellCheck={false} placeholder={ENDERECO_LOJA[canal].exemplo} data-testid="conectar-dominio" />
          </Field>
        )}
        {!conta && (
          <Field label="Apelido da conta (opcional)" hint="Para reconhecer a conta na lista. Vazio usa o nome do vendedor no canal.">
            <Input value={apelido} onChange={(e) => setApelido(e.target.value)} maxLength={80} autoComplete="off" />
          </Field>
        )}
        <div className="cv-callout aviso" role="note">
          <Warning className="ic" weight="fill" />
          <div><b>Só vendedor com CNPJ (pessoa jurídica).</b> Contas de pessoa física emitem outro documento fiscal e ainda não são aceitas.</div>
        </div>
        {canal === "shopee" && (
          <div className="cv-callout" role="note">
            <Info className="ic" />
            <div>Na Shopee, autorize a <b>loja</b> (não a conta principal do grupo de lojas). A autorização é válida por cerca de um ano; depois, reconecte.</div>
          </div>
        )}
        {canal === "nuvemshop" && (
          <div className="cv-callout" role="note">
            <Info className="ic" />
            <div>Na Nuvemshop, você instala o aplicativo do Nitrous na <b>sua loja</b>. A autorização não expira; a reconexão só é necessária se o aplicativo for desinstalado.</div>
          </div>
        )}
        {canal === "shopify" && (
          <div className="cv-callout" role="note">
            <Info className="ic" />
            <div>Na Shopify, você instala o aplicativo do Nitrous na <b>sua loja</b>. A loja precisa vender em <b>reais (BRL)</b>. A autorização é renovada automaticamente; a reconexão só é necessária se o aplicativo for desinstalado.</div>
          </div>
        )}
        {canal === "tray" && (
          <div className="cv-callout" role="note">
            <Info className="ic" />
            <div>Na Tray, você instala o aplicativo do Nitrous na <b>sua loja</b>. A autorização é renovada automaticamente; a reconexão só é necessária se o aplicativo for desinstalado ou se a Tray recusar a renovação.</div>
          </div>
        )}
        {canal === "magalu" && (
          <div className="cv-callout" role="note">
            <Info className="ic" />
            <div>Entre com o seu <b>ID Magalu</b> e selecione a <b>loja</b> que o Nitrous vai atender. Dos dados do comprador, são recebidos apenas os exigidos pela nota fiscal.</div>
          </div>
        )}
        {canal === "amazon" && (
          <div className="cv-callout" role="note">
            <Info className="ic" />
            <div>Entre na <b>Seller Central da Amazon Brasil</b> com a conta de vendedor e autorize o Nitrous. Os pedidos são consultados a cada poucos minutos, e o estoque é atualizado apenas nos anúncios que você mesmo despacha (não nos da Amazon FBA).</div>
          </div>
        )}
        <div className="cv-callout" role="note">
          <Lock className="ic" />
          <div>O Nitrous solicitará permissão para <b>ler e atualizar anúncios, pedidos e envios</b>. Você pode revogar quando quiser, no próprio canal.</div>
        </div>
      </div>
    </Modal>
  );
}

function CartaoConta({ c, onReconectar }: { c: Conta; onReconectar: (c: Conta) => void }) {
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const { confirm, node } = useConfirm();
  const sit = SITUACAO_CONTA[c.situacao]!;
  const sincronizar = useMutation({
    mutationFn: () => api.call(api.client.POST("/canais/contas/{id}/sincronizar", { params: { path: { id: c.id } } })),
    onSuccess: () => { toast("Consulta solicitada. Pedidos e anúncios novos serão recebidos em instantes."); qc.invalidateQueries({ queryKey: ["canais"] }); },
    onError: (e) => toast(msgErro(e)),
  });
  const desconectar = useMutation({
    mutationFn: () => api.call(api.client.POST("/canais/contas/{id}/desconectar", { params: { path: { id: c.id } } })),
    onSuccess: () => { toast("Conta desconectada. Pedidos e vínculos ficam como histórico."); qc.invalidateQueries({ queryKey: ["canais"] }); },
    onError: (e) => toast(msgErro(e)),
  });
  return (
    <section className="cv-conta card-like" data-testid="conta-canal" data-situacao={c.situacao}>
      <header>
        <MarcaCanal canal={c.canal} />
        <div className="cv-conta-nome">
          <h3>{NOME_CANAL[c.canal] ?? c.canal} · {c.apelido}</h3>
          <small>Vendedor <span className="mono">{c.ext_conta_id}</span> · {c.tipo_pessoa === "PJ" ? "Pessoa jurídica" : c.tipo_pessoa}</small>
        </div>
        <Selo tom={sit.tom}>{sit.texto}</Selo>
      </header>
      {c.situacao === "reconectar" && (
        <div className="cv-callout perigo" role="alert">
          <Warning className="ic" weight="fill" />
          <div><b>{c.erro_msg || "O canal recusou o acesso da conta."}</b> Pedidos e estoque desta conta estão suspensos. Ao reconectar, os envios pendentes são realizados automaticamente e os pedidos do período são importados.</div>
        </div>
      )}
      <dl className="cv-fatos">
        <div><dt>Atende a loja</dt><dd>{c.loja_nome}</dd></div>
        <div><dt>Última sincronização</dt><dd>{haTempoNunca(c.ultima_sync_em)}</dd></div>
        <div><dt>Na fila</dt><dd>{c.jobs_pendentes} {c.jobs_pendentes === 1 ? "tarefa" : "tarefas"}</dd></div>
        <div><dt>Falhas</dt><dd className={c.jobs_falhos ? "cv-neg" : ""}>{c.jobs_falhos}</dd></div>
      </dl>
      <footer>
        {c.situacao === "reconectar" && can("canais.configurar") && <button className="btn primary sm" onClick={() => onReconectar(c)}><Plug className="ic" />Reconectar</button>}
        {c.situacao === "conectada" && can("canais.sincronizar") && <Button className="sm" carregando={sincronizar.isPending} onClick={() => sincronizar.mutate()} data-testid="conta-sincronizar"><ArrowsClockwise className="ic" />Sincronizar</Button>}
        {c.situacao !== "desconectada" && can("canais.anuncios.ver") && <Link className="btn sm" to="/canais/anuncios" search={{ conta: c.id } as never}>Ver anúncios</Link>}
        <Link className="btn sm" to="/canais/configuracoes" search={{ conta: c.id } as never}>Configurar</Link>
        {c.situacao !== "desconectada" && can("canais.configurar") && (
          <button className="btn sm cv-desc" onClick={async () => (await confirm("Desconectar a conta?", `O Nitrous para de enviar estoque e preço e de importar pedidos de «${c.apelido}». Pedidos e vínculos ficam como histórico.`, "Desconectar", true)) && desconectar.mutate()}>Desconectar</button>
        )}
      </footer>
      {node}
    </section>
  );
}

const NIVEL = { info: { t: "Informação", tom: "info" }, aviso: { t: "Atenção", tom: "wait" }, erro: { t: "Falhou", tom: "cancel" } } as const;

/** Atividade e falhas. Cada falha traz a ação que a resolve: tentar de novo o envio, importar o pedido ou abrir o pedido. */
function AtividadeLista({ contas }: { contas: Conta[] }) {
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const [soFalhas, setSoFalhas] = useState(false);
  const [aberto, setAberto] = useState<string | null>(null);
  const r = useQuery({
    queryKey: ["canais", "atividade", soFalhas],
    queryFn: () => api.call(api.client.GET("/canais/atividade", { params: { query: { per_page: 20, nivel: soFalhas ? "erro" : undefined } } })),
    placeholderData: keepPreviousData,
    refetchInterval: 15_000,
  });
  const acao = useMutation({
    mutationFn: async (a: Atividade) => {
      const d = (a.detalhe ?? {}) as Record<string, unknown>;
      const alvo = String(d.alvo ?? "");
      const tipo = String(d.tipo ?? "");
      if ((tipo === "estoque" || tipo === "preco") && alvo) {
        await api.call(api.client.POST("/canais/anuncios/{id}/reenviar", { params: { path: { id: alvo } }, body: tipo === "estoque" ? { estoque: true } : { preco: true } }));
      } else if (tipo === "nfe_canal" && alvo) {
        await api.call(api.client.POST("/canais/pedidos/{id}/enviar-nfe", { params: { path: { id: alvo } } }));
      } else if (tipo === "pedido" && alvo) {
        await api.call(api.client.POST("/canais/pedidos/importar", { body: { conta_id: a.conta_id, ext_pedido_id: alvo } }));
      } else {
        await api.call(api.client.POST("/canais/contas/{id}/sincronizar", { params: { path: { id: a.conta_id } } }));
      }
    },
    onSuccess: () => { toast("Nova tentativa na fila."); qc.invalidateQueries({ queryKey: ["canais"] }); },
    onError: (e) => toast(msgErro(e)),
  });
  const itens = r.data?.items ?? [];
  const ativa = (id: string) => contas.some((c) => c.id === id && c.situacao === "conectada");
  return (
    <section className="cv-atividade" aria-labelledby="cv-ativ-t">
      <div className="cv-sec-cab">
        <h2 id="cv-ativ-t">Atividade recente e falhas</h2>
        <div className="seg" role="group" aria-label="Filtro da atividade">
          <button aria-pressed={!soFalhas} onClick={() => setSoFalhas(false)}>Tudo</button>
          <button aria-pressed={soFalhas} onClick={() => setSoFalhas(true)} data-testid="atividade-so-falhas">Somente falhas</button>
        </div>
      </div>
      {r.isLoading ? <Spinner /> : r.isError ? <Empty title="Não foi possível carregar a atividade" text="Tente novamente em instantes." /> : itens.length === 0 ? (
        <Empty icon={<Info />} title={soFalhas ? "Nenhuma falha" : "Nenhum registro ainda"} text={soFalhas ? "Quando um envio ou uma importação falhar, a causa e a ação aparecem aqui." : "Conecte uma conta para ver a atividade dos canais."} />
      ) : (
        <TabelaResponsiva rotulo="Atividade recente e falhas" className="table-wrap" colunas={[{ id: "quando", label: "Data e hora", prioridade: 1 }, { id: "conta", label: "Conta", prioridade: 2 }, { id: "msg", label: "Ocorrência", prioridade: 1 }, { id: "res", label: "Resultado", prioridade: 1 }, { id: "ac", label: "Ações", prioridade: 1, papel: "acoes" }]}>
          <table data-testid="atividade-lista">
            <thead><tr><th>Data e hora</th><th>Conta</th><th>Ocorrência</th><th>Resultado</th><ThAcoes /></tr></thead>
            <tbody>
              {itens.map((a) => {
                const d = (a.detalhe ?? {}) as Record<string, unknown>;
                const pedidoCanal = typeof d.pedido_canal === "string" ? d.pedido_canal : "";
                const n = NIVEL[a.nivel];
                return (
                  <tr key={a.id} data-testid="atividade-linha" data-nivel={a.nivel}>
                    <td className="num">{diaHoraBR(a.em)}</td>
                    <td>{a.apelido}</td>
                    <td className="cv-quebra">{a.mensagem}</td>
                    <td><Selo tom={n.tom}>{n.t}</Selo></td>
                    <td className="cv-ac">
                      {a.nivel === "erro" && pedidoCanal && can("canais.pedidos.ver") && <button className="btn sm" onClick={() => setAberto(pedidoCanal)}>Ver pedido</button>}
                      {a.nivel === "erro" && !pedidoCanal && a.tipo === "falha_job" && ativa(a.conta_id) && can("canais.sincronizar") && (
                        <Button className="sm" carregando={acao.isPending && acao.variables?.id === a.id} onClick={() => acao.mutate(a)} data-testid="atividade-tentar">Tentar novamente</Button>
                      )}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </TabelaResponsiva>
      )}
      <DrawerPedido id={aberto} onFechar={() => setAberto(null)} />
    </section>
  );
}

/** Só o total de uma lista (anúncios ou pedidos) com um filtro, para os números do topo. */
function useTotal(lista: "an" | "pd", filtro: string, ativo: boolean) {
  return useQuery({
    queryKey: ["canais", lista, "total", filtro],
    enabled: ativo,
    queryFn: () => lista === "an"
      ? api.call(api.client.GET("/canais/anuncios", { params: { query: { per_page: 1, filtro: (filtro || undefined) as never } } })).then((x) => x.total)
      : api.call(api.client.GET("/canais/pedidos", { params: { query: { per_page: 1, filtro: (filtro || undefined) as never } } })).then((x) => x.total),
  });
}

export function Canais() {
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  useRetornoConexao();
  const contas = useContas(can("canais.ver"));
  // erro-silencioso: só o atalho para os pedidos de dados a entregar; sem ele a aba e a tela «Dados de consumidores» seguem iguais e têm o erro próprio
  const aEntregar = (usePrivacidadeCanais(can("canais.configurar")).data ?? []).filter((p) => !p.entregue_em).length;
  const [conectar, setConectar] = useState<Conta | "nova" | null>(null);
  const lista = contas.data ?? [];
  const canaisOn = new Set((useCanaisDisponiveis().data ?? []).map((d) => d.canal));
  const conectadas = lista.filter((c) => c.situacao === "conectada");
  const anTodos = useTotal("an", "", can("canais.anuncios.ver") && lista.length > 0);
  const anVinc = useTotal("an", "vinculados", can("canais.anuncios.ver") && lista.length > 0);
  const anSem = useTotal("an", "sem_vinculo", can("canais.anuncios.ver") && lista.length > 0);
  const pdFaturar = useTotal("pd", "sem_nota", can("canais.pedidos.ver") && lista.length > 0);
  const pdPend = useTotal("pd", "pendentes", can("canais.pedidos.ver") && lista.length > 0);
  const falhas = lista.reduce((s, c) => s + c.jobs_falhos, 0);
  const fila = lista.reduce((s, c) => s + c.jobs_pendentes, 0);
  const sincTodas = useMutation({
    mutationFn: () => Promise.all(conectadas.map((c) => api.call(api.client.POST("/canais/contas/{id}/sincronizar", { params: { path: { id: c.id } } })))),
    onSuccess: () => { toast("Consulta solicitada em todas as contas conectadas."); qc.invalidateQueries({ queryKey: ["canais"] }); },
    onError: (e) => toast(msgErro(e)),
  });
  return (
    <CanaisPagina
      titulo="Canais conectados"
      perm="canais.ver"
      acoes={
        <>
          {can("canais.sincronizar") && conectadas.length > 0 && <Button carregando={sincTodas.isPending} onClick={() => sincTodas.mutate()} data-testid="sincronizar-todas"><ArrowsClockwise className="ic" />Sincronizar agora</Button>}
          {can("canais.configurar") && <button className="btn primary" onClick={() => setConectar("nova")} data-testid="conectar-conta"><Plus className="ic plus" />Conectar conta</button>}
        </>
      }
    >
      <AvisoAtualizar q={contas} />
      {aEntregar > 0 && (
        <div className="cv-callout perigo" role="status" data-testid="canais-privacidade-aviso">
          <Warning className="ic" weight="fill" />
          <div>
            <b>{aEntregar === 1 ? "1 pedido de dados de consumidor" : `${aEntregar} pedidos de dados de consumidores`} a entregar (LGPD).</b>{" "}
            <Link to={"/canais/privacidade" as never}>Ver os pedidos e os prazos</Link>
          </div>
        </div>
      )}
      {/* TD-ERRO-LISTAS-e: o erro ganha o motivo e o «Tentar de novo»; com as contas em cache, elas seguem na tela */}
      <CorpoDaLista
        q={contas}
        oque="os canais"
        vazio={lista.length === 0 ? (
          <Empty
            icon={<Globe />}
            title="Nenhuma conta conectada"
            text="Conecte o Mercado Livre, a Shopee, a Nuvemshop, a Shopify, a Tray, o Magalu ou a Amazon para vincular anúncios aos seus produtos, manter estoque e preço em dia e receber os pedidos como vendas do Nitrous."
            action={can("canais.configurar") ? <button className="btn primary" onClick={() => setConectar("nova")}><Plus className="ic plus" />Conectar conta</button> : <span className="muted" data-testid="canais-sem-permissao">Solicite a conexão a um administrador.</span>}
          />
        ) : null}
      >
        <>
          {/* UX-50: os cinco totais dos números do topo falam numa faixa só */}
          <ErroApoio consultas={[[anTodos, OQUE.totaisCanais], [anVinc, OQUE.totaisCanais], [anSem, OQUE.totaisCanais], [pdFaturar, OQUE.totaisCanais], [pdPend, OQUE.totaisCanais]]} />
          <div className="stats reveal" data-testid="canais-resumo">
            <div className="stat"><div className="l">Contas conectadas</div><div className="v num">{conectadas.length}<span className="cv-de"> de {lista.length}</span></div><div className="d">{lista.length - conectadas.length ? `${lista.length - conectadas.length} exigem atenção` : "Todas em dia"}</div></div>
            <div className="stat"><div className="l">Anúncios vinculados</div><div className="v num">{anVinc.data ?? "—"}<span className="cv-de"> de {anTodos.data ?? "—"}</span></div><div className="d">{anSem.data ?? 0} sem vínculo</div></div>
            <div className="stat"><div className="l">Pedidos a faturar</div><div className="v num">{pdFaturar.data ?? "—"}</div><div className="d">{pdPend.data ?? 0} com pendência</div></div>
            <div className="stat"><div className="l">Falhas de sincronização</div><div className={`v num ${falhas ? "cv-neg" : ""}`}>{falhas}</div><div className="d">{fila} na fila</div></div>
          </div>
          <div className="cv-contas">
            {lista.map((c) => <CartaoConta key={c.id} c={c} onReconectar={setConectar} />)}
            {CANAIS.filter((k) => k !== "ml" && !lista.some((c) => c.canal === k)).map((k) => (
              <section key={k} className="cv-conta card-like cv-em-breve" data-testid={`canal-${k}-livre`}>
                <header><MarcaCanal canal={k} /><div className="cv-conta-nome"><h3>{NOME_CANAL[k]}</h3><small>Ainda não conectada</small></div><Selo tom="draft">{canaisOn.has(k) ? "Disponível" : AGUARDA_CREDENCIAIS.includes(k) ? "Aguardando credenciais" : "Em breve"}</Selo></header>
                <p className="cv-muted">{ehLojaPropria(k) ? `Pedidos, produtos, estoque e preço da sua loja ${NOME_CANAL[k]}` : `Pedidos, estoque e preço ${k === "magalu" ? "do" : "da"} ${NOME_CANAL[k]}`} seguem o mesmo caminho do Mercado Livre, na mesma tela.{canaisOn.has(k) ? " Use «Conectar conta» para vincular a loja." : ` Depende do cadastro do aplicativo do Nitrous ${emCanal(k)}.`}</p>
              </section>
            ))}
          </div>
          <AtividadeLista contas={lista} />
        </>
      </CorpoDaLista>
      <ConectarModal aberto={conectar !== null} conta={conectar && conectar !== "nova" ? conectar : undefined} onClose={() => setConectar(null)} />
    </CanaisPagina>
  );
}
