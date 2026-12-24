import "./canais.css";
import { DownloadSimple, Info, ShieldCheck } from "@phosphor-icons/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, useCan } from "../../lib/session";
import { msgErro } from "../../lib/erro";
import { dataHoraBR, salvarArquivo } from "../../lib/format";
import { Button, Empty, useConfirm, useToast } from "../../ui/ui";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar } from "../../ui/ErroCarregar";
import { ItemPedidoTitular } from "../cadastros/ItemPedidoTitular";
import { CanaisPagina, NOME_CANAL, Selo, usePrivacidadeCanais, type PedidoDeDados } from "./comum";
import { situacaoDoPrazo } from "./privacidade-prazo";

// Os pedidos de dados de consumidores (LGPD) que os canais de venda mandam: a empresa baixa a exportação, entrega ao consumidor e marca.

function Pedido({ p }: { p: PedidoDeDados }) {
  const toast = useToast();
  const qc = useQueryClient();
  const { confirm, node } = useConfirm();
  // a leitura da exportação vai para a auditoria: só busca quando a pessoa pede
  const baixar = useMutation({
    mutationFn: () => api.call(api.client.GET("/canais/privacidade/{id}", { params: { path: { id: p.id } } })),
    onSuccess: (d) => salvarArquivo(new Blob([JSON.stringify(d.dados, null, 2)], { type: "application/json" }), `dados-consumidor-${p.canal}-${p.ext_solicitacao_id}.json`),
    onError: (e) => toast(msgErro(e, "Não foi possível baixar os dados."), "erro"),
  });
  const entregar = useMutation({
    mutationFn: () => api.call(api.client.POST("/canais/privacidade/{id}/entregue", { params: { path: { id: p.id } } })),
    onSuccess: () => { toast("Pedido marcado como entregue"); qc.invalidateQueries({ queryKey: ["canais", "privacidade"] }); },
    onError: (e) => toast(msgErro(e, "Não foi possível marcar como entregue."), "erro"),
  });
  const prazo = situacaoDoPrazo(p);
  return (
    <ItemPedidoTitular testid="privacidade-canal-item" titulo={<>{NOME_CANAL[p.canal] ?? p.canal} · {p.conta_apelido} <Selo tom={prazo.tom}>{prazo.selo}</Selo></>}
      pedidoEm={dataHoraBR(p.criado_em)} prazoEm={p.prazo_em} andamento={p.entregue_em ? `entregue em ${dataHoraBR(p.entregue_em)} (${p.no_prazo ? "no prazo" : "fora do prazo"})` : prazo.texto}>
      <small>Número do pedido no canal: {p.ext_solicitacao_id}</small>
      <div className="priv-acoes">
        <Button className="sm" carregando={baixar.isPending} onClick={() => baixar.mutate()} data-testid="privacidade-canal-baixar">
          <DownloadSimple className="ic" />Baixar os dados
        </Button>
        {!p.entregue_em && (
          <Button className="sm primary" carregando={entregar.isPending} data-testid="privacidade-canal-entregar"
            onClick={async () => (await confirm("Marcar como entregue?", "Marque só depois de entregar os dados ao consumidor. Fica registrado com o seu nome e o dia.", "Marcar como entregue")) && entregar.mutate()}>
            <ShieldCheck className="ic" />Marcar como entregue
          </Button>
        )}
      </div>
      {node}
    </ItemPedidoTitular>
  );
}

export function PrivacidadeCanais() {
  const can = useCan();
  const q = usePrivacidadeCanais(can("canais.configurar"));
  // o que falta entregar primeiro, do prazo mais curto para o mais longo; depois o histórico
  const itens = [...(q.data ?? [])].sort((a, b) => Number(!!a.entregue_em) - Number(!!b.entregue_em) || (a.entregue_em ? b.criado_em.localeCompare(a.criado_em) : a.criado_em.localeCompare(b.criado_em)));
  return (
    <CanaisPagina titulo="Dados de consumidores" perm="canais.configurar">
      <div className="cv-callout" role="note">
        <Info className="ic" />
        <div>Quando um consumidor pede, pelo canal de venda, os dados que a empresa guarda dele, o pedido aparece aqui. <b>O canal não envia por você</b>: baixe os dados, entregue ao consumidor em até 15 dias (LGPD) e marque como entregue.</div>
      </div>
      <AvisoAtualizar q={q} />
      <CorpoDaLista q={q} oque="os pedidos de dados" vazio={itens.length === 0 ? <Empty icon={<ShieldCheck />} title="Nenhum pedido de consumidor" text="Os pedidos que os canais mandarem aparecem aqui, com o prazo de cada um." /> : null}>
        <ul className="priv-lista" data-testid="privacidade-canais">
          {itens.map((p) => <Pedido key={p.id} p={p} />)}
        </ul>
      </CorpoDaLista>
    </CanaisPagina>
  );
}
