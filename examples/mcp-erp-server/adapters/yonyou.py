"""用友 YonBIP / U8+ OpenAPI 适配器。

协议参考用友开放平台自建应用认证（selfAppAuth）：
  - 签名串：`appKey{appKey}timestamp{ts_ms}`
  - HMAC-SHA256 + Base64 + URL 编码
  - 换取凭证：`GET /iuap-api-auth/open-auth/selfAppAuth/getAccessToken?appKey=...&timestamp=...&signature=...`
  - 业务接口：
    - 库存现存量：/yonbip/scm/stock/currentstock/list
    - 销售订单：  /yonbip/sd/voucherorder/list
    - 采购订单/请购：/yonbip/cpu/pureq/list
    - 应收应付：  /yonbip/fi/arap/list
    - 采购请购草稿保存：/yonbip/cpu/pureq/save（严格 draft-only）

配置环境变量：
  YONYOU_BASE_URL     示例：https://api.yonyoucloud.com
  YONYOU_APP_KEY      自建应用 AppKey
  YONYOU_APP_SECRET   自建应用 AppSecret
  YONYOU_DATA_CENTER  账套 / 数据中心编码（可选）
"""

from __future__ import annotations

import base64
from datetime import date
import hashlib
import hmac
import json
import math
import os
import time
from typing import Any, Callable
import urllib.parse

from .base import (
    ERPAdapter,
    ERPAdapterError,
    HTTPResponse,
    TransportCallable,
    default_http_transport,
    parse_iso_date,
    summarize_ar_ap,
)

_TOKEN_PATH = "/iuap-api-auth/open-auth/selfAppAuth/getAccessToken"
_INVENTORY_PATH = "/yonbip/scm/stock/currentstock/list"
_SALES_PATH = "/yonbip/sd/voucherorder/list"
_PURCHASE_PATH = "/yonbip/cpu/pureq/list"
_ARAP_PATH = "/yonbip/fi/arap/list"
_PURCHASE_DRAFT_SAVE_PATH = "/yonbip/cpu/pureq/save"


def compute_self_app_signature(app_key: str, app_secret: str, timestamp_ms: int | str) -> str:
    """计算用友 selfAppAuth HMAC-SHA256 Base64 签名（未 URL 编码的原始 Base64 串）。"""
    signing_str = f"appKey{app_key}timestamp{timestamp_ms}"
    digest = hmac.new(
        app_secret.encode("utf-8"),
        signing_str.encode("utf-8"),
        hashlib.sha256,
    ).digest()
    return base64.b64encode(digest).decode("ascii")


def _to_float(val: Any, default: float = 0.0) -> float:
    if val is None or val == "":
        return default
    try:
        return float(val)
    except (TypeError, ValueError):
        return default


def _extract_records(data: Any) -> list[dict[str, Any]]:
    if isinstance(data, list):
        return [x for x in data if isinstance(x, dict)]
    if isinstance(data, dict):
        for key in ("recordList", "records", "list", "rows", "items"):
            val = data.get(key)
            if isinstance(val, list):
                return [x for x in val if isinstance(x, dict)]
    return []


class YonyouAdapter(ERPAdapter):
    """用友 YonBIP / U8+ OpenAPI 真实适配器。"""

    def __init__(
        self,
        base_url: str | None = None,
        app_key: str | None = None,
        app_secret: str | None = None,
        data_center: str | None = None,
        timeout: float | None = None,
        transport: TransportCallable | None = None,
        clock: Callable[[], float] | None = None,
        today_fn: Callable[[], date] | None = None,
    ) -> None:
        self.base_url = (base_url if base_url is not None else os.getenv("YONYOU_BASE_URL", "")).strip().rstrip("/")
        self.app_key = (app_key if app_key is not None else os.getenv("YONYOU_APP_KEY", "")).strip()
        self.app_secret = (app_secret if app_secret is not None else os.getenv("YONYOU_APP_SECRET", "")).strip()
        self.data_center = (
            data_center if data_center is not None else os.getenv("YONYOU_DATA_CENTER", "")
        ).strip()
        self.timeout = float(timeout if timeout is not None else os.getenv("YONYOU_TIMEOUT_SECONDS", "15"))
        self._transport: TransportCallable = transport or default_http_transport
        self._clock = clock or time.time
        self._today_fn = today_fn or date.today
        self._access_token: str = ""
        self._token_expires_at: float = 0.0

    def _require_config(self) -> None:
        missing = [
            name
            for name, val in (
                ("YONYOU_BASE_URL", self.base_url),
                ("YONYOU_APP_KEY", self.app_key),
                ("YONYOU_APP_SECRET", self.app_secret),
            )
            if not val
        ]
        if missing:
            raise ERPAdapterError(f"Yonyou adapter missing required config: {', '.join(missing)}")

    def _parse_json_response(self, resp: HTTPResponse, path: str) -> dict[str, Any]:
        try:
            parsed = json.loads(resp.body.decode("utf-8")) if resp.body else {}
        except (UnicodeDecodeError, json.JSONDecodeError) as exc:
            raise ERPAdapterError(
                f"Yonyou returned invalid JSON on {path} (HTTP {resp.status}): {resp.body[:200]!r}"
            ) from exc
        if not isinstance(parsed, dict):
            raise ERPAdapterError(f"Yonyou returned non-object payload on {path}")
        return parsed

    def _get_access_token(self, force_refresh: bool = False) -> str:
        self._require_config()
        now = self._clock()
        if not force_refresh and self._access_token and now < self._token_expires_at:
            return self._access_token

        ts_ms = str(int(now * 1000))
        sig_b64 = compute_self_app_signature(self.app_key, self.app_secret, ts_ms)
        query = urllib.parse.urlencode(
            {
                "appKey": self.app_key,
                "timestamp": ts_ms,
                "signature": sig_b64,
            },
            quote_via=urllib.parse.quote,
        )
        url = f"{self.base_url}{_TOKEN_PATH}?{query}"
        resp = self._transport("GET", url, {"Accept": "application/json"}, None, self.timeout)
        if resp.status >= 400:
            raise ERPAdapterError(f"Yonyou getAccessToken HTTP {resp.status}")
        payload = self._parse_json_response(resp, _TOKEN_PATH)
        code = str(payload.get("code", ""))
        if code not in ("00000", "200"):
            raise ERPAdapterError(
                f"Yonyou getAccessToken failed (code={code}): {payload.get('message', '')}"
            )
        data = payload.get("data") or {}
        token = str(data.get("access_token") or "").strip()
        if not token:
            raise ERPAdapterError("Yonyou getAccessToken returned empty access_token")
        expire_sec = int(data.get("expire") or 7200)
        # 提前 60 秒续期，避免边界临界过期
        ttl = max(expire_sec - 60, 1) if expire_sec > 60 else expire_sec
        self._access_token = token
        self._token_expires_at = now + ttl
        return token

    def _post_api(self, path: str, body: dict[str, Any]) -> Any:
        for attempt in range(2):
            token = self._get_access_token(force_refresh=(attempt > 0))
            query = urllib.parse.urlencode({"access_token": token})
            url = f"{self.base_url}{path}?{query}"
            headers = {"Content-Type": "application/json", "Accept": "application/json"}
            if self.data_center:
                headers["dataCenter"] = self.data_center
            raw_body = json.dumps(body, ensure_ascii=False).encode("utf-8")
            resp = self._transport("POST", url, headers, raw_body, self.timeout)
            if resp.status == 401 and attempt == 0:
                self._access_token = ""
                continue
            if resp.status >= 400:
                raise ERPAdapterError(f"Yonyou API HTTP {resp.status} on {path}")
            payload = self._parse_json_response(resp, path)
            code = str(payload.get("code", ""))
            if code != "200":
                msg = str(payload.get("message") or "")
                if attempt == 0 and ("token" in msg.lower() or code in ("310014", "401")):
                    self._access_token = ""
                    continue
                raise ERPAdapterError(f"Yonyou API error on {path} (code={code}): {msg}")
            return payload.get("data")
        raise ERPAdapterError(f"Yonyou API retry exhausted on {path}")

    def adapter_status(self) -> dict[str, Any]:
        configured = all(bool(x) for x in (self.base_url, self.app_key, self.app_secret))
        connected = False
        error_msg = ""
        if configured:
            try:
                connected = bool(self._get_access_token())
            except ERPAdapterError as exc:
                error_msg = str(exc)
        return {
            "adapter": "yonyou",
            "vendor": "Yonyou YonBIP / U8+ OpenAPI",
            "configured": configured,
            "connected": connected,
            "endpoint": self.base_url or "(unconfigured)",
            "data_center": self.data_center,
            **({"error": error_msg} if error_msg else {}),
        }

    def query_inventory(
        self,
        keyword: str = "",
        warehouse: str = "",
        low_stock_only: bool = False,
    ) -> list[dict[str, Any]]:
        body: dict[str, Any] = {"pageIndex": 1, "pageSize": 50}
        if keyword.strip():
            body["keyword"] = keyword.strip()
        if warehouse.strip():
            body["warehouseName"] = warehouse.strip()
        if self.data_center:
            body["dataCenter"] = self.data_center

        data = self._post_api(_INVENTORY_PATH, body)
        records = _extract_records(data)
        kw = keyword.strip().lower()
        wh = warehouse.strip().lower()
        items: list[dict[str, Any]] = []
        for r in records:
            code = str(r.get("productCode") or r.get("materialCode") or r.get("code") or "")
            name = str(r.get("productName") or r.get("materialName") or r.get("name") or "")
            wh_name = str(r.get("warehouseName") or r.get("stockName") or "")
            if kw and kw not in code.lower() and kw not in name.lower():
                continue
            if wh and wh not in wh_name.lower():
                continue
            on_hand = _to_float(r.get("currentqty") or r.get("onHandQty") or r.get("baseQty"))
            available = _to_float(r.get("availableqty") or r.get("availableQty") or on_hand)
            safety = _to_float(r.get("safetyStockQty") or r.get("minStockQty"))
            low_stock = safety > 0 and (available < safety or on_hand < safety)
            if low_stock_only and not low_stock:
                continue
            items.append(
                {
                    "material_code": code,
                    "material_name": name,
                    "warehouse_name": wh_name,
                    "on_hand_qty": on_hand,
                    "available_qty": available,
                    "safety_stock_qty": safety,
                    "low_stock": low_stock,
                    "source_form": "yonbip/scm/stock/currentstock",
                }
            )
        return items

    def query_sales_orders(
        self,
        status: str = "",
        customer: str = "",
        overdue_only: bool = False,
    ) -> list[dict[str, Any]]:
        body: dict[str, Any] = {"pageIndex": 1, "pageSize": 50}
        if status.strip():
            body["status"] = status.strip()
        if customer.strip():
            body["agentName"] = customer.strip()

        data = self._post_api(_SALES_PATH, body)
        records = _extract_records(data)
        today = self._today_fn()
        st = status.strip().lower()
        cust = customer.strip().lower()
        items: list[dict[str, Any]] = []
        for r in records:
            item_status = str(r.get("statusName") or r.get("status") or "")
            cust_name = str(r.get("agentName") or r.get("customerName") or "")
            if st and st not in item_status.lower():
                continue
            if cust and cust not in cust_name.lower():
                continue
            due_str = str(r.get("hopeReceiveDate") or r.get("deliveryDate") or "")[:10]
            due_dt = parse_iso_date(due_str)
            close_flag = bool(r.get("closed")) or item_status in ("已关闭", "已完成", "CLOSE")
            overdue = bool(due_dt is not None and due_dt < today and not close_flag)
            if overdue_only and not overdue:
                continue
            items.append(
                {
                    "bill_no": str(r.get("code") or r.get("billNo") or ""),
                    "order_date": str(r.get("vouchdate") or r.get("orderDate") or "")[:10],
                    "customer_name": cust_name,
                    "status": item_status,
                    "amount": _to_float(r.get("payMoney") or r.get("orderAmount") or r.get("totalMoney")),
                    "delivery_due_date": due_str,
                    "close_status": "已关闭" if close_flag else "正常",
                    "overdue": overdue,
                    "source_form": "yonbip/sd/voucherorder",
                }
            )
        return items

    def query_purchase_orders(
        self,
        status: str = "",
        supplier: str = "",
    ) -> list[dict[str, Any]]:
        body: dict[str, Any] = {"pageIndex": 1, "pageSize": 50}
        if status.strip():
            body["status"] = status.strip()
        if supplier.strip():
            body["supplierName"] = supplier.strip()

        data = self._post_api(_PURCHASE_PATH, body)
        records = _extract_records(data)
        st = status.strip().lower()
        sup = supplier.strip().lower()
        items: list[dict[str, Any]] = []
        for r in records:
            item_status = str(r.get("statusName") or r.get("status") or "")
            sup_name = str(r.get("supplierName") or r.get("vendorName") or "")
            if st and st not in item_status.lower():
                continue
            if sup and sup not in sup_name.lower():
                continue
            items.append(
                {
                    "bill_no": str(r.get("code") or r.get("billNo") or ""),
                    "order_date": str(r.get("vouchdate") or r.get("orderDate") or "")[:10],
                    "supplier_name": sup_name,
                    "status": item_status,
                    "amount": _to_float(r.get("totalMoney") or r.get("amount")),
                    "source_form": "yonbip/cpu/pureq",
                }
            )
        return items

    def query_ar_ap_summary(
        self,
        kind: str = "all",
        counterparty: str = "",
    ) -> dict[str, Any]:
        wanted = (kind or "all").strip().lower()
        if wanted not in ("all", "ar", "ap"):
            raise ValueError(f"unsupported ar/ap kind: {kind!r}; expected all/ar/ap")

        body: dict[str, Any] = {"pageIndex": 1, "pageSize": 50, "kind": wanted}
        if counterparty.strip():
            body["counterpartyName"] = counterparty.strip()

        data = self._post_api(_ARAP_PATH, body)
        records = _extract_records(data)
        today = self._today_fn()
        items: list[dict[str, Any]] = []
        for r in records:
            raw_kind = str(r.get("kind") or r.get("billType") or "AR").strip().upper()
            kind_tag = "AP" if raw_kind.startswith("AP") or "应付" in raw_kind else "AR"
            due_str = str(r.get("dueDate") or r.get("endDate") or "")[:10]
            due_dt = parse_iso_date(due_str)
            unsettled = _to_float(r.get("unsettledAmount") or r.get("leftMoney"))
            overdue_days = int(r.get("overdueDays") or 0)
            if overdue_days == 0 and due_dt is not None and unsettled > 0 and due_dt < today:
                overdue_days = (today - due_dt).days
            items.append(
                {
                    "bill_no": str(r.get("code") or r.get("billNo") or ""),
                    "kind": kind_tag,
                    "counterparty_name": str(r.get("counterpartyName") or r.get("customerName") or r.get("supplierName") or ""),
                    "due_date": due_str,
                    "total_amount": _to_float(r.get("totalAmount") or r.get("oriSum")),
                    "unsettled_amount": unsettled,
                    "overdue_days": overdue_days,
                    "overdue": overdue_days > 0,
                    "status": "已核销" if unsettled <= 0 else "未核销",
                    "source_form": "yonbip/fi/arap",
                }
            )
        return summarize_ar_ap(items, kind=wanted, counterparty=counterparty)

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

        # 严格只暂存草稿，禁止自动提交审批。
        body = {
            "data": {
                "_status": "Insert",
                "isDraft": True,
                "autoSubmit": False,
                "memo": clean_reason,
                "requesterName": requester.strip() or "WeKnora Agent",
                "details": [
                    {
                        "_status": "Insert",
                        "productCode": code,
                        "qty": float(qty),
                        "requirementDate": need_date.strip()[:10],
                        "memo": clean_reason,
                    }
                ],
            }
        }
        data = self._post_api(_PURCHASE_DRAFT_SAVE_PATH, body)
        bill_no = ""
        if isinstance(data, dict):
            bill_no = str(data.get("code") or data.get("billNo") or data.get("id") or "")
        return {
            "bill_no": bill_no,
            "material_code": code,
            "qty": float(qty),
            "need_date": need_date.strip()[:10],
            "reason": clean_reason,
            "requester": requester.strip() or "WeKnora Agent",
            "status": "draft_saved_pending_erp_audit",
            "auto_audited": False,
            "adapter": "yonyou",
            "source_form": "yonbip/cpu/pureq",
            "message": "用友 YonBIP 采购请购草稿已保存（未提交自动审批），请前往用友审批流确认。",
        }
