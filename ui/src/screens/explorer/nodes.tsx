import { Handle, Position, type Node, type NodeProps } from "@xyflow/react";
import type { GraphWarning } from "../../api/types";
import styles from "./Explorer.module.css";

export type ServiceNodeData = {
  title: string;
  version: string;
  operations: number;
  faded: boolean;
  selected: boolean;
};

export type SubjectNodeData = {
  address: string;
  wildcard: boolean;
  warnings: GraphWarning[];
  faded: boolean;
  selected: boolean;
};

export type ServiceFlowNode = Node<ServiceNodeData, "service">;
export type SubjectFlowNode = Node<SubjectNodeData, "subject">;
export type FlowNode = ServiceFlowNode | SubjectFlowNode;

function cls(...names: (string | false | undefined)[]): string {
  return names.filter(Boolean).join(" ");
}

export function ServiceNode({ data }: NodeProps<ServiceFlowNode>) {
  return (
    <div className={cls(styles.svc, data.faded && styles.faded, data.selected && styles.svcSelected)}>
      <Handle type="target" position={Position.Left} className={styles.handle} isConnectable={false} />
      <span className={styles.svcTitle}>{data.title}</span>
      <span className={styles.svcMeta}>
        {data.version && `${data.version} · `}
        {data.operations} {data.operations === 1 ? "operation" : "operations"}
      </span>
      <Handle type="source" position={Position.Right} className={styles.handle} isConnectable={false} />
    </div>
  );
}

export const warningText: Record<GraphWarning["kind"], string> = {
  "schema-mismatch": "schema differs",
  "different-brokers": "may be different brokers",
};

export function SubjectNode({ data }: NodeProps<SubjectFlowNode>) {
  return (
    <div className={cls(styles.sub, "mono", data.wildcard && styles.subPattern, data.faded && styles.faded, data.selected && styles.subSelected)}>
      <Handle type="target" position={Position.Left} className={styles.handle} isConnectable={false} />
      <span className={styles.subLabel}>{data.address}</span>
      {data.warnings.length > 0 && (
        <span className={styles.warnBadge} title={data.warnings.map((w) => w.message).join("\n")}>
          {data.warnings.map((w) => warningText[w.kind]).join(" · ")}
        </span>
      )}
      <Handle type="source" position={Position.Right} className={styles.handle} isConnectable={false} />
    </div>
  );
}

export const nodeTypes = { service: ServiceNode, subject: SubjectNode };
