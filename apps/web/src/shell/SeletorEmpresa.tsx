import { msgErroLocal } from "../lib/erro";
import { Buildings, CaretUpDown, Check } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api, session } from "../lib/session";
import { Popover, useToast } from "../ui/ui";

/**
 * Seletor de empresa do grupo econômico (EMP-02). Chunk à parte: a casca só o baixa quando o «quem sou eu» diz que a pessoa tem
 * 2 ou mais empresas; quem tem uma só não vê nada diferente no topo.
 */
export default function SeletorEmpresa({ empresa }: { empresa?: string }) {
  const toast = useToast();
  const qc = useQueryClient();
  const nav = useNavigate();
  const [trocando, setTrocando] = useState(false);
  // erro-silencioso: sem a lista o seletor só não aparece; o menu da conta (sair, senha, grupo) segue usável
  const { data } = useQuery({ queryKey: ["empresas-grupo"], queryFn: () => api.call(api.client.GET("/auth/empresas")), staleTime: 60_000 });
  const trocar = async (id: string, nome: string, fechar: () => void) => {
    fechar();
    setTrocando(true);
    try {
      await session.trocarEmpresa(id);
      // nada da empresa anterior fica em memória: as consultas fora da tela saem e as da tela (a casca, o «me» com a loja atual)
      // recomeçam e buscam de novo. Um qc.clear() tirava o cache, mas a casca montada seguia mostrando a empresa anterior.
      qc.removeQueries({ type: "inactive" });
      await qc.resetQueries();
      nav({ to: "/" });
      toast(`Empresa alterada para ${nome}`);
    } catch (e) {
      toast(msgErroLocal(e, "Não foi possível trocar de empresa."));
    } finally {
      setTrocando(false);
    }
  };
  return (
    <Popover
      align="right"
      titulo="Suas empresas"
      trigger={({ toggle, ref, open }) => (
        <button ref={ref} className="icon-btn" aria-label={`Trocar de empresa (atual: ${empresa ?? "…"})`} title="Trocar de empresa" aria-expanded={open} disabled={trocando} onClick={toggle} data-testid="trocar-empresa">
          <Buildings className="ic" />
          <CaretUpDown className="ic" style={{ width: 10, height: 10, color: "var(--text-3)" }} />
        </button>
      )}
    >
      {(fechar) => (
        <>
          <div className="h">Suas empresas</div>
          {(data?.empresas ?? []).map((e) => (
            <button key={e.tenant_id} className="it" data-testid="empresa-do-grupo" onClick={() => (e.atual ? fechar() : void trocar(e.tenant_id, e.nome, fechar))} aria-current={e.atual || undefined}>
              <Buildings className="ic" />
              <div>{e.nome}</div>
              {e.atual && <Check className="ic chk" />}
            </button>
          ))}
        </>
      )}
    </Popover>
  );
}
