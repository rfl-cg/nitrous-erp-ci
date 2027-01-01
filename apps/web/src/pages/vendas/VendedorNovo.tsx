import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { msgErroSimples } from "../../lib/erro";
import { api, useMe } from "../../lib/session";
import { Button, Field, Input, Modal, useToast } from "../../ui/ui";

/**
 * «Adicionar novo» do seletor de vendedor: cadastra o funcionário só com o nome, na loja atual e sem acesso ao sistema
 * (os mesmos campos obrigatórios do cadastro completo). O resto se completa depois em Cadastros › Funcionários.
 */
export function VendedorNovo({ aoCadastrar, aoFechar }: { aoCadastrar: (f: { id: string; nome: string }) => void; aoFechar: () => void }) {
  const me = useMe();
  const qc = useQueryClient();
  const toast = useToast();
  const [nome, setNome] = useState("");
  const [erro, setErro] = useState("");
  const [salvando, setSalvando] = useState(false);
  const salvar = async () => {
    const loja = me.data?.loja_atual.id;
    if (!nome.trim()) return setErro("Informe o nome.");
    if (!loja || salvando) return;
    setSalvando(true);
    try {
      const f = await api.call(api.client.POST("/funcionarios", { body: { nome: nome.trim(), lojas: [loja], acesso: { permitir: false } } }));
      await qc.invalidateQueries({ queryKey: ["funcionarios"] });
      void qc.invalidateQueries({ queryKey: ["total"] });
      toast("Funcionário cadastrado");
      aoCadastrar({ id: f.id, nome: f.nome });
    } catch (e) {
      setErro(msgErroSimples(e, "Não foi possível cadastrar o vendedor agora."));
    } finally {
      setSalvando(false);
    }
  };
  return (
    <Modal
      open
      onClose={aoFechar}
      title="Novo vendedor"
      footer={
        <>
          <button type="button" className="btn ghost" onClick={aoFechar}>
            Cancelar
          </button>
          <Button className="primary" carregando={salvando} onClick={() => void salvar()} data-testid="vendedor-novo-salvar">
            Cadastrar
          </Button>
        </>
      }
    >
      <form onSubmit={(e) => (e.preventDefault(), void salvar())}>
        <Field label="Nome" req error={erro}>
          <Input value={nome} onChange={(e) => (setNome(e.target.value), setErro(""))} maxLength={150} aria-label="Nome do vendedor" />
        </Field>
        <p className="muted" style={{ margin: "8px 0 0" }}>Cadastrado nesta loja, sem acesso ao sistema. Complete a ficha depois em Cadastros › Funcionários.</p>
      </form>
    </Modal>
  );
}
