import { msgErroSimples } from "../../lib/erro";
import { apiNum, parseNum } from "../../lib/numeros";
import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api } from "../../lib/session";
import { buscarClientesCadastro } from "../../lib/listas-apoio";
import { BuscaCampo } from "../../ui/BuscaCampo";
import { CampoEscolhido } from "../../ui/CampoEscolhido";
import { Field, Modal, useToast } from "../../ui/ui";
import "./espera.css";
import { PessoaSugerida } from "../../ui/Sugestao";
import { RECENTES_CLIENTE } from "../../lib/recentes";

// EST-08: «Avisar quando chegar». Anota o cliente na lista de espera do produto; quando o saldo da loja cobrir a quantidade, o vendedor recebe
// uma tarefa na Agenda e um aviso no sino. Nada é enviado ao cliente. Usado na linha do pedido (cliente e quantidade já conhecidos) e na ficha do produto.

type Pessoa = { id: string; nome: string };

export function EsperaModal({
  open,
  onClose,
  item,
  cliente,
  quantidade,
  pedidoId,
  lojaId,
}: {
  open: boolean;
  onClose: () => void;
  item: { id: string; nome: string };
  /** Cliente já escolhido (pedido). Sem ele, o campo de busca aparece. */
  cliente?: Pessoa | null;
  quantidade?: string;
  pedidoId?: string;
  lojaId?: string;
}) {
  const toast = useToast();
  const qc = useQueryClient();
  const [escolhido, setEscolhido] = useState<Pessoa | null>(null);
  const [qtde, setQtde] = useState<string | null>(null);
  const [obs, setObs] = useState("");
  const [salvando, setSalvando] = useState(false);
  const cli = cliente ?? escolhido;
  const valor = qtde ?? (quantidade && parseNum(quantidade) > 0 ? quantidade : "1");
  const decimal = apiNum(valor);
  const valida = !!cli && Number(decimal) > 0;

  const fechar = () => {
    setEscolhido(null);
    setQtde(null);
    setObs("");
    onClose();
  };
  const salvar = async () => {
    if (!cli) return;
    setSalvando(true);
    try {
      await api.call(api.client.POST("/lista-espera", { body: { cliente_id: cli.id, item_id: item.id, quantidade: decimal, observacao: obs.trim() || undefined, loja_id: lojaId, pedido_id: pedidoId } }));
      void qc.invalidateQueries({ queryKey: ["lista-espera"] });
      toast(`${cli.nome} entrou na lista de espera. Você avisa quando o produto chegar.`);
      fechar();
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível anotar na lista de espera agora."), "erro");
    } finally {
      setSalvando(false);
    }
  };

  return (
    <Modal
      open={open}
      onClose={fechar}
      title="Avisar quando chegar"
      footer={
        <>
          <button className="btn ghost" onClick={fechar}>Cancelar</button>
          <button className="btn primary" disabled={!valida || salvando} onClick={() => void salvar()} data-testid="espera-salvar">Anotar na lista</button>
        </>
      }
    >
      <div className="fgrid">
        <Field label="Produto" span={2}>
          <input value={item.nome} readOnly aria-label="Produto" />
        </Field>
        <Field como="div" label="Cliente" req span={2}>
          {cli ? (
            <CampoEscolhido className="espera-cli" nome={cli.nome} campo="Cliente" testid="espera-cliente" textoBotao="Trocar" onLimpar={cliente ? undefined : () => setEscolhido(null)} />
          ) : (
            <BuscaCampo
              label="Cliente"
              placeholder="Digite o nome, o documento ou o telefone"
              buscar={buscarClientesCadastro}
              recentes={RECENTES_CLIENTE}
              render={(p, q) => <PessoaSugerida nome={p.nome} documento={p.documento_formatado} q={q} />}
              onPick={(p) => setEscolhido({ id: p.id, nome: p.nome })}
            />
          )}
        </Field>
        <Field label="Quantidade" req>
          <input value={valor} onChange={(e) => setQtde(e.target.value)} inputMode="decimal" data-testid="espera-quantidade" />
        </Field>
        <Field label="Observação" span={2} hint="Opcional. Aparece na tarefa da Agenda.">
          <input value={obs} onChange={(e) => setObs(e.target.value)} maxLength={500} placeholder="Ex.: prefere a cor azul" data-testid="espera-obs" />
        </Field>
      </div>
      <p className="muted" style={{ marginBottom: 0 }}>Quando o saldo da loja cobrir a quantidade, você recebe uma tarefa na Agenda e um aviso no sino. Nada é enviado ao cliente.</p>
    </Modal>
  );
}
