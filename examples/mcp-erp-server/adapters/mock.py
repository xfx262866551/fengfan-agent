"""Mock ERP 适配器：读取本地 erp_data.json，开箱即用。"""

from __future__ import annotations

from collections import deque
import copy
from datetime import datetime
import json
import math
from pathlib import Path
import threading
from typing import Any

from .base import ERPAdapter, ERPAdapterError, parse_iso_date, summarize_ar_ap

DEFAULT_DATA_PATH = Path(__file__).resolve().parent.parent / "erp_data.json"


class MockERPAdapter(ERPAdapter):
    """内存演示适配器：数据结构对齐金蝶云星空与用友 YonBIP。"""

    def __init__(self, data_path: Path | str | None = None) -> None:
        self._data_path = Path(data_path) if data_path else DEFAULT_DATA_PATH
        with self._data_path.open(encoding="utf-8") as fh:
            self._seed: dict[str, Any] = json.load(fh)
        self._lock = threading.Lock()
        self._draft_seq = 0
        self._drafts: deque[dict[str, Any]] = deque(maxlen=1000)

    def adapter_status(self) -> dict[str, Any]:
        return {
            "adapter": "mock",
            "vendor": "Fengfan Demo ERP (Kingdee K3Cloud / Yonyou YonBIP Compatible)",
            "connected": True,
            "endpoint": str(self._data_path.name),
            "as_of_date": self._seed.get("as_of_date", ""),
            "draft_count": len(self._drafts),
        }

    def query_inventory(
        self,
        keyword: str = "",
        warehouse: str = "",
        low_stock_only: bool = False,
    ) -> list[dict[str, Any]]:
        kw = (keyword or "").strip().lower()
        wh = (warehouse or "").strip().lower()
        rows: list[dict[str, Any]] = []
        for item in self._seed.get("inventory", []):
            code = str(item.get("material_code", ""))
            name = str(item.get("material_name", ""))
            cat = str(item.get("category", ""))
            wh_name = str(item.get("warehouse_name", ""))
            if kw and kw not in code.lower() and kw not in name.lower() and kw not in cat.lower():
                continue
            if wh and wh not in wh_name.lower():
                continue
            on_hand = float(item.get("on_hand_qty", 0))
            available = float(item.get("available_qty", 0))
            safety = float(item.get("safety_stock_qty", 0))
            low_stock = available < safety or on_hand < safety
            if low_stock_only and not low_stock:
                continue
            row = copy.deepcopy(item)
            row["on_hand_qty"] = on_hand
            row["available_qty"] = available
            row["safety_stock_qty"] = safety
            row["low_stock"] = low_stock
            row["source_form"] = "STK_Inventory(mock)"
            rows.append(row)
        return rows

    def query_sales_orders(
        self,
        status: str = "",
        customer: str = "",
        overdue_only: bool = False,
    ) -> list[dict[str, Any]]:
        st = (status or "").strip().lower()
        cust = (customer or "").strip().lower()
        rows: list[dict[str, Any]] = []
        for item in self._seed.get("sales_orders", []):
            item_status = str(item.get("status", ""))
            cust_name = str(item.get("customer_name", ""))
            if st and st not in item_status.lower():
                continue
            if cust and cust not in cust_name.lower():
                continue
            is_overdue = bool(item.get("overdue", False))
            if overdue_only and not is_overdue:
                continue
            row = copy.deepcopy(item)
            row["source_form"] = "SAL_SaleOrder(mock)"
            rows.append(row)
        return rows

    def query_purchase_orders(
        self,
        status: str = "",
        supplier: str = "",
    ) -> list[dict[str, Any]]:
        st = (status or "").strip().lower()
        sup = (supplier or "").strip().lower()
        rows: list[dict[str, Any]] = []
        for item in self._seed.get("purchase_orders", []):
            item_status = str(item.get("status", ""))
            sup_name = str(item.get("supplier_name", ""))
            if st and st not in item_status.lower():
                continue
            if sup and sup not in sup_name.lower():
                continue
            row = copy.deepcopy(item)
            row["source_form"] = "PUR_PurchaseOrder(mock)"
            rows.append(row)
        return rows

    def query_ar_ap_summary(
        self,
        kind: str = "all",
        counterparty: str = "",
    ) -> dict[str, Any]:
        items = copy.deepcopy(self._seed.get("ar_ap_ledger", []))
        for item in items:
            item["overdue"] = (
                float(item.get("unsettled_amount", 0) or 0) > 0
                and int(item.get("overdue_days", 0) or 0) > 0
            )
        return summarize_ar_ap(items, kind=kind, counterparty=counterparty)

    def create_purchase_requisition_draft(
        self,
        material_code: str,
        qty: float,
        need_date: str,
        reason: str,
        requester: str = "",
    ) -> dict[str, Any]:
        code = (material_code or "").strip()
        if not code:
            raise ERPAdapterError("material_code is required")
        try:
            qty_val = float(qty) if qty is not None else float("nan")
        except (TypeError, ValueError) as exc:
            raise ERPAdapterError("qty must be a finite positive number") from exc
        if not math.isfinite(qty_val) or qty_val <= 0:
            raise ERPAdapterError("qty must be greater than 0")
        if parse_iso_date(need_date) is None:
            raise ERPAdapterError("need_date must be a valid YYYY-MM-DD date")
        clean_reason = (reason or "").strip()
        if not clean_reason:
            raise ERPAdapterError("reason is required")

        with self._lock:
            self._draft_seq += 1
            seq = self._draft_seq
            date_tag = datetime.now().strftime("%Y%m%d")
            bill_no = f"PR-{date_tag}-{seq:03d}"

            matched = next(
                (
                    x
                    for x in self._seed.get("inventory", [])
                    if str(x.get("material_code", "")).lower() == code.lower()
                ),
                None,
            )
            draft = {
                "bill_no": bill_no,
                "material_code": matched["material_code"] if matched else code,
                "material_name": matched["material_name"] if matched else "",
                "qty": qty_val,
                "need_date": need_date.strip()[:10],
                "reason": clean_reason,
                "requester": (requester or "").strip() or "WeKnora Agent",
                "status": "draft_saved_pending_erp_audit",
                "auto_audited": False,
                "adapter": "mock",
                "source_form": "PUR_Requisition",
                "message": "采购申请草稿已保存（未自动提交审核），请由采购人员在 ERP 中复核并提交审批。",
            }
            self._drafts.append(draft)
            return copy.deepcopy(draft)
