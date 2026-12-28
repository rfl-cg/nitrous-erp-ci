import { useFormatosGerais } from "../../lib/gerais";
import { msgErro } from "../../lib/erro";
import { ArrowRight, CheckCircle, Circle, Link as LinkIcon, Receipt, Warning, X } from "@phosphor-icons/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useEffect, useState } from "react";
import { api, useCan } from "../../lib/session";
import { brl, diaHoraBR } from "../../lib/format";
import { Button, Drawer, Spinner, useToast } from "../../ui/ui";
import { MarcaCanal, NOME_CANAL, ehLojaPropria, nfeDoPedido, type Pedido, Selo, rotuloStatus } from "./comum";
import { juntar, LinhaProduto } from "../../ui/LinhaProduto";

// CV-06: gaveta do pedido do canal. Mostra a linha do tempo, as pendências com a ação de cada uma, a NF-e e os valores do canal.

const PENDENCIA_ACAO: Record<string, string> = {
  sem_itens: "Os itens deste pedido ainda não foram recebidos do canal.",
  item_sem_vinculo: "Um item do pedido ainda não está vinculado a um produto do Nitrous.",
  cliente: "Não foi possível cadastrar o comprador.",
  situacao: "A situação de venda selecionada para este status não pôde ser aplicada.",
  estoque: "Saldo insuficiente para baixar o estoque deste pedido.",
  financeiro: "Não foi possível gerar o financeiro do pedido.",
  total: "O canal não permitiu confirmar o valor líquido do pedido (desconto sem valor). Confira o pedido no canal antes de emitir a nota.",
};

/** Emite a NF-e (lote) de pedidos do canal e a leva ao canal. Devolve o lote para acompanhar. */
export function useFaturarPedidos() {
  const toast = useToast();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (ids: string[]) => api.call(api.client.POST("/canais/pedidos/nfe", { body: { pedido_ids: ids } })),
    onSuccess: (r) => {
      toast(r.pedidos === 1 ? "NF-e na fila de emissão." : `${r.pedidos} NF-e na fila de emissão.`);
      qc.invalidateQueries({ queryKey: ["canais"] });
    },
    onError: (e) => toast(msgErro(e, "Não foi possível emitir a NF-e.")),
  });
}

export function DrawerPedido({ id, onFechar }: { id: string | null; onFechar: () => void }) {
  const fmt = useFormatosGerais();
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  // fechada, a gaveta mantém o último pedido na tela enquanto desliza para fora
  const [ultimo, setUltimo] = useState<string | null>(null);
  useEffect(() => { if (id) setUltimo(id); }, [id]);
  const alvo = id ?? ultimo;
  const q = useQuery({
    queryKey: ["canais", "pedido", alvo],
    enabled: !!alvo,
    queryFn: () => api.call(api.client.GET("/canais/pedidos/{id}", { params: { path: { id: alvo! } } })),
    refetchInterval: (s) => (s.state.data?.nfe === "em_andamento" ? 2000 : false),
  });
  const p = q.data;
  const faturar = useFaturarPedidos();
  const tentar = useMutation({
    mutationFn: (x: Pedido) => api.call(api.client.POST("/canais/pedidos/importar", { body: { conta_id: x.conta_id, ext_pedido_id: x.ext_pedido_id } })),
    onSuccess: () => { toast("Nova tentativa na fila. O pedido é atualizado em instantes."); qc.invalidateQueries({ queryKey: ["canais"] }); },
    onError: (e) => toast(msgErro(e)),
  });
  const reenviar = useMutation({
    mutationFn: (x: Pedido) => api.call(api.client.POST("/canais/pedidos/{id}/enviar-nfe", { params: { path: { id: x.id } } })),
    onSuccess: () => { toast("Envio da NF-e ao canal na fila."); qc.invalidateQueries({ queryKey: ["canais"] }); },
    onError: (e) => toast(msgErro(e)),
  });
  const semVinculo = p?.itens.find((i) => !i.item_id);
  const nfe = p ? nfeDoPedido(p) : null;
  const temNota = !!p?.nota_id;
  return (
    <Drawer open={!!id} onClose={onFechar} label="Pedido do canal">
      <div className="cv-drawer" data-testid="pedido-canal-detalhe">
        {!p ? <div className="cv-dr-centro">{q.isError ? <p>Não foi possível carregar o pedido.</p> : <Spinner />}</div> : (
          <>
            <header className="drawer-head">
              <div className="row1">
                <MarcaCanal canal={p.canal} />
                <div className="cv-dr-tit"><h2>Pedido <span className="mono">{p.ext_pedido_id}</span></h2><p>{NOME_CANAL[p.canal] ?? p.canal} · {p.conta_apelido}</p></div>
                <div className="tools"><button className="icon-btn" onClick={onFechar} aria-label="Fechar"><X className="ic" /></button></div>
              </div>
            </header>
            <div className="drawer-body cv-dr-corpo">
              {p.pendencia && (
                <div className="cv-callout aviso" role="alert" data-testid="pedido-pendencia">
                  <Warning className="ic" weight="fill" />
                  <div>
                    <b>{p.pendencia}</b>
                    <p>{PENDENCIA_ACAO[p.pendencia_codigo ?? ""] ?? "O pedido ficou incompleto no Nitrous."}</p>
                    <div className="cv-acoes-linha">
                      {p.pendencia_codigo === "item_sem_vinculo" && can("canais.anuncios.editar") && semVinculo && (
                        <Link className="btn sm primary" to="/canais/anuncios" search={{ busca: semVinculo.anuncio } as never} onClick={onFechar} data-testid="pedido-vincular-item"><LinkIcon className="ic" />Vincular item</Link>
                      )}
                      {can("canais.sincronizar") && <Button className="sm" carregando={tentar.isPending} onClick={() => tentar.mutate(p)} data-testid="pedido-tentar">Tentar novamente</Button>}
                    </div>
                  </div>
                </div>
              )}
              {p.numero_venda !== null && p.pedido_id && (
                <div className="cv-callout" role="note">
                  <LinkIcon className="ic" />
                  <div>Importado como a venda <Link to="/vendas/$id" params={{ id: p.pedido_id }} onClick={onFechar}><b>nº {p.numero_venda}</b></Link>, na situação <b>{p.situacao || "—"}</b>.</div>
                </div>
              )}
              <dl className="cv-kv">
                <div><dt>Cliente</dt><dd>{p.cliente_nome || p.comprador}</dd></div>
                <div><dt>Comprador no canal</dt><dd>{p.comprador}</dd></div>
                <div><dt>Status no canal</dt><dd>{rotuloStatus(p.status_canal)}</dd></div>
                <div><dt>Comprado em</dt><dd>{diaHoraBR(p.criado_no_canal_em)}</dd></div>
              </dl>
              <h3 className="cv-h3">Itens</h3>
              <ul className="lp-lista" aria-label="Itens do pedido">
                {p.itens.map((i, n) => (
                  <LinhaProduto
                    key={n}
                    foto={i.foto_id}
                    nome={<b>{i.item_nome || i.titulo || i.anuncio}</b>}
                    secundaria={juntar(i.sku ? <span className="mono">{i.sku}</span> : "sem SKU", i.variacao, <>anúncio <span className="mono">{i.anuncio}</span></>)}
                    colunas={[
                      { titulo: "Quantidade", valor: i.qtd },
                      { titulo: "Preço", valor: fmt.valorUnit(i.preco) },
                      { titulo: "Total", valor: brl(i.total ?? "0") },
                    ]}
                  >
                    {!i.item_id && <div><Selo tom="wait">Sem vínculo</Selo></div>}
                  </LinhaProduto>
                ))}
              </ul>
              <h3 className="cv-h3">Andamento</h3>
              <ol className="cv-tl" data-testid="pedido-linha-tempo">
                {(p.linha_do_tempo ?? []).length === 0 && <li className="off"><Circle className="ic" /><div>Sem eventos ainda</div></li>}
                {(p.linha_do_tempo ?? []).map((e, n) => (
                  <li key={n} className={e.nivel === "erro" ? "err" : e.nivel === "aviso" ? "warn" : "ok"}>
                    {e.nivel === "info" ? <CheckCircle className="ic" weight="fill" /> : <Warning className="ic" weight="fill" />}
                    <div>{e.mensagem}</div>
                    <time>{diaHoraBR(e.em)}</time>
                  </li>
                ))}
              </ol>
              <div className="cv-nfe" data-testid="pedido-nfe" data-nfe={p.nfe}>
                <div className="cv-nfe-cab"><b>NF-e</b>{nfe && <Selo tom={nfe.tom}>{nfe.texto}</Selo>}</div>
                {p.nota_numero !== null && <div>Nota nº {p.nota_numero}{p.nota_status ? ` · ${p.nota_status}` : ""}</div>}
                {p.nfe_enviada_em && <div>Enviada ao canal em {diaHoraBR(p.nfe_enviada_em)}</div>}
                {p.nfe_erro && <div className="cv-neg">{p.nfe_erro}</div>}
                <small>A nota é emitida com o intermediador do canal e o atendimento «operação não presencial, pela Internet».</small>
              </div>
              <h3 className="cv-h3">Valores do canal</h3>
              <dl className="cv-kv">
                <div><dt>Mercadorias</dt><dd className="num">{brl(p.bruto)}</dd></div>
                <div><dt>Frete pago pelo comprador</dt><dd className="num">{brl(p.frete_comprador)}</dd></div>
                <div><dt>Comissão do canal</dt><dd className="num cv-neg">− {brl(p.comissao)}</dd></div>
                <div><dt>Tarifa fixa</dt><dd className="num cv-neg">− {brl(p.tarifa_fixa)}</dd></div>
                <div><dt>Frete pago pela empresa</dt><dd className="num cv-neg">− {brl(p.frete_vendedor)}</dd></div>
                <div><dt>Líquido</dt><dd className="num"><b>{brl(p.liquido)}</b></dd></div>
              </dl>
            </div>
            <footer className="cv-dr-foot">
              <button className="btn" onClick={onFechar}>Fechar</button>
              {can("canais.pedidos.faturar") && p.pedido_id && (p.nfe === "sem_nota" || (p.nfe === "erro" && !temNota)) && !p.pendencia && p.status_canal !== "cancelado" && (
                <Button className="primary" carregando={faturar.isPending} onClick={() => faturar.mutate([p.id])} data-testid="pedido-emitir-nfe"><Receipt className="ic" />{ehLojaPropria(p.canal) ? "Emitir NF-e" : "Emitir NF-e e enviar ao canal"}</Button>
              )}
              {can("canais.pedidos.faturar") && !ehLojaPropria(p.canal) && (p.nfe === "autorizada" || (p.nfe === "erro" && temNota)) && (
                <Button className="primary" carregando={reenviar.isPending} onClick={() => reenviar.mutate(p)} data-testid="pedido-enviar-nfe">Enviar NF-e ao canal<ArrowRight className="ic" /></Button>
              )}
            </footer>
          </>
        )}
      </div>
    </Drawer>
  );
}
