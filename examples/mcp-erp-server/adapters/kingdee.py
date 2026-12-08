"""金蝶云星空（Kingdee K3Cloud）WebAPI 适配器。

协议参考金蝶云星空标准 WebAPI：
  - 认证：AuthService.LoginByAppSecret.common.kdsvc（返回 kdservice-sessionid Cookie）
  - 表单查询：DynamicFormService.ExecuteBillQuery.common.kdsvc
  - 单据暂存：DynamicFormService.Save.common.kdsvc（严格 IsAutoSubmitAndAudit=False）

配置环境变量：
  KINGDEE_BASE_URL   示例：https://erp.example.com/k3cloud
  KINGDEE_ACCT_ID    账套 ID
  KINGDEE_USERNAME   WebAPI 集成用户名
  KINGDEE_APP_ID     第三方应用 AppID
  KINGDEE_APP_SECRET 第三方应用 AppSecret
  KINGDEE_LCID       语言 ID（默认 2052 简体中文）
"""

from __future__ import annotations

from datetime import date
import json
import math
import os
import re
from typing import Any, Callable

from .base import (
    ERPAdapter,
    ERPAdapterError,
    HTTPResponse,
    TransportCallable,
    default_http_transport,
    parse_iso_date,
    summarize_ar_ap,
)

_LOGIN_PATH = "Kingdee.BOS.WebApi.ServicesStub.AuthService.LoginByAppSecret.common.kdsvc"
_QUERY_PATH = "Kingdee.BOS.WebApi.ServicesStub.DynamicFormService.ExecuteBillQuery.common.kdsvc"
_SAVE_PATH = "Kingdee.BOS.WebApi.ServicesStub.DynamicFormService.Save.common.kdsvc"

_DOC_STATUS_MAP = {
    "A": "创建",
    "B": "审核中",
    "C": "已审核",
    "D": "重新审核",
    "Z": "暂存",
}

_DOC_STATUS_REVERSE = {v: k for k, v in _DOC_STATUS_MAP.items()}


def _escape_k3_filter(val: str) -> str:
    """转义 K3Cloud FilterString 字面量中的单引号与反斜杠，防过滤注入。"""
    return val.replace("\\", "\\\\").replace("'", "''").strip()


def _to_float(val: Any, default: float = 0.0) -> float:
    if val is None or val == "":
        return default
    try:
        return float(val)
    except (TypeError, ValueError):
        return default


def _extract_session_cookie(headers: dict[str, str]) -> str:
    for k, v in headers.items():
        if k.lower() == "set-cookie":
            m = re.search(r"kdservice-sessionid=([^;\s,]+)", v, flags=re.IGNORECASE)
            if m:
                return m.group(1).strip()
    return ""


def _looks_like_session_expired(payload: Any) -> bool:
    text = json.dumps(payload, ensure_ascii=False).lower()
    return any(
        marker in text
        for marker in (
            "please login",
            "session",
            "会话已过期",
            "会话超时",
            "未登录",
            "重新登录",
        )
    )


class KingdeeAdapter(ERPAdapter):
    """金蝶云星空 K3Cloud WebAPI 真实适配器。"""

    def __init__(
        self,
        base_url: str | None = None,
        acct_id: str | None = None,
        username: str | None = None,
        app_id: str | None = None,
        app_secret: str | None = None,
        lcid: int | None = None,
        timeout: float | None = None,
        transport: TransportCallable | None = None,
        today_fn: Callable[[], date] | None = None,
    ) -> None:
        self.base_url = (base_url if base_url is not None else os.getenv("KINGDEE_BASE_URL", "")).strip().rstrip("/")
        self.acct_id = (acct_id if acct_id is not None else os.getenv("KINGDEE_ACCT_ID", "")).strip()
        self.username = (username if username is not None else os.getenv("KINGDEE_USERNAME", "")).strip()
        self.app_id = (app_id if app_id is not None else os.getenv("KINGDEE_APP_ID", "")).strip()
        self.app_secret = (
            app_secret if app_secret is not None else os.getenv("KINGDEE_APP_SECRET", "")
        ).strip()
        if lcid is not None:
            self.lcid = int(lcid)
        else:
            self.lcid = int((os.getenv("KINGDEE_LCID", "2052") or "2052").strip())
        self.timeout = float(timeout if timeout is not None else os.getenv("KINGDEE_TIMEOUT_SECONDS", "15"))
        self._transport: TransportCallable = transport or default_http_transport
        self._today_fn = today_fn or date.today
        self._session_id: str = ""

    def _require_config(self) -> None:
        missing = [
            name
            for name, val in (
                ("KINGDEE_BASE_URL", self.base_url),
                ("KINGDEE_ACCT_ID", self.acct_id),
                ("KINGDEE_USERNAME", self.username),
                ("KINGDEE_APP_ID", self.app_id),
                ("KINGDEE_APP_SECRET", self.app_secret),
            )
            if not val
        ]
        if missing:
            raise ERPAdapterError(f"Kingdee adapter missing required config: {', '.join(missing)}")

    def _url(self, service_path: str) -> str:
        return f"{self.base_url}/{service_path}"

    def _post_json(
        self,
        service_path: str,
        payload: dict[str, Any],
        headers: dict[str, str] | None = None,
    ) -> tuple[HTTPResponse, Any]:
        req_headers = {"Content-Type": "application/json", "Accept": "application/json"}
        if headers:
            req_headers.update(headers)
        body = json.dumps(payload, ensure_ascii=False).encode("utf-8")
        resp = self._transport("POST", self._url(service_path), req_headers, body, self.timeout)
        try:
            parsed = json.loads(resp.body.decode("utf-8")) if resp.body else None
        except (UnicodeDecodeError, json.JSONDecodeError) as exc:
            raise ERPAdapterError(
                f"Kingdee returned invalid JSON (HTTP {resp.status}): {resp.body[:200]!r}"
            ) from exc
        return resp, parsed

    def _login(self) -> str:
        self._require_config()
        payload = {
            "acctID": self.acct_id,
            "username": self.username,
            "appId": self.app_id,
            "appSecret": self.app_secret,
            "lcid": self.lcid,
        }
        resp, data = self._post_json(_LOGIN_PATH, payload)
        if resp.status >= 400:
            raise ERPAdapterError(f"Kingdee LoginByAppSecret failed: HTTP {resp.status}")
        if not isinstance(data, dict):
            raise ERPAdapterError("Kingdee LoginByAppSecret returned non-object response")
        is_ok = data.get("IsSuccessByAPI")
        login_type = data.get("LoginResultType")
        if is_ok is False or (is_ok is None and login_type not in (1, "1", True)):
            msg = data.get("Message") or data.get("MessageCode") or "authentication rejected"
            raise ERPAdapterError(f"Kingdee login failed: {msg}")

        sid = _extract_session_cookie(resp.headers) or str(data.get("KDSVCSessionId", "")).strip()
        if not sid:
            raise ERPAdapterError("Kingdee login succeeded without kdservice-sessionid cookie")
        self._session_id = sid
        return sid

    def _post_authed(self, service_path: str, payload: dict[str, Any]) -> Any:
        if not self._session_id:
            self._login()

        for attempt in range(2):
            headers = {"Cookie": f"kdservice-sessionid={self._session_id}"}
            resp, data = self._post_json(service_path, payload, headers=headers)
            if resp.status == 401 and attempt == 0:
                self._session_id = ""
                self._login()
                continue
            if resp.status >= 400:
                raise ERPAdapterError(f"Kingdee API HTTP {resp.status} on {service_path}")
            if self._is_error_payload(data):
                if attempt == 0 and _looks_like_session_expired(data):
                    self._session_id = ""
                    self._login()
                    continue
                raise ERPAdapterError(f"Kingdee API error: {self._format_api_error(data)}")
            return data
        raise ERPAdapterError("Kingdee API retry exhausted after session refresh")

    @staticmethod
    def _is_error_payload(data: Any) -> bool:
        if isinstance(data, dict):
            res = data.get("Result")
            if isinstance(res, dict):
                rs = res.get("ResponseStatus")
                if isinstance(rs, dict) and rs.get("IsSuccess") is False:
                    return True
        if (
            isinstance(data, list)
            and data
            and isinstance(data[0], list)
            and data[0]
            and isinstance(data[0][0], dict)
        ):
            res = data[0][0].get("Result")
            if isinstance(res, dict):
                rs = res.get("ResponseStatus")
                if isinstance(rs, dict) and rs.get("IsSuccess") is False:
                    return True
        return False

    @staticmethod
    def _format_api_error(data: Any) -> str:
        rs: dict[str, Any] = {}
        if isinstance(data, dict) and isinstance(data.get("Result"), dict):
            rs = data["Result"].get("ResponseStatus") or {}
        elif (
            isinstance(data, list)
            and data
            and isinstance(data[0], list)
            and data[0]
            and isinstance(data[0][0], dict)
            and isinstance(data[0][0].get("Result"), dict)
        ):
            rs = data[0][0]["Result"].get("ResponseStatus") or {}
        errors = rs.get("Errors") or []
        if isinstance(errors, list) and errors:
            msgs = [str(e.get("Message") or e) if isinstance(e, dict) else str(e) for e in errors]
            return "; ".join(msgs)
        return json.dumps(data, ensure_ascii=False)[:300]

    def _execute_bill_query(
        self,
        form_id: str,
        field_keys: list[str],
        filter_string: str = "",
        limit: int = 50,
    ) -> list[dict[str, Any]]:
        payload = {
            "data": {
                "FormId": form_id,
                "FieldKeys": ",".join(field_keys),
                "FilterString": filter_string,
                "OrderString": "",
                "TopRowCount": 0,
                "StartRow": 0,
                "Limit": limit,
                "SubSystemId": "",
            }
        }
        raw_rows = self._post_authed(_QUERY_PATH, payload)
        if not isinstance(raw_rows, list):
            raise ERPAdapterError(f"Kingdee ExecuteBillQuery({form_id}) returned non-list payload")
        results: list[dict[str, Any]] = []
        for row in raw_rows:
            if not isinstance(row, list):
                continue
            mapped = {
                key: row[idx] if idx < len(row) else None
                for idx, key in enumerate(field_keys)
            }
            results.append(mapped)
        return results

    def adapter_status(self) -> dict[str, Any]:
        configured = all(
            bool(x)
            for x in (self.base_url, self.acct_id, self.username, self.app_id, self.app_secret)
        )
        connected = False
        error_msg = ""
        if configured:
            try:
                if not self._session_id:
                    self._login()
                connected = bool(self._session_id)
            except ERPAdapterError as exc:
                error_msg = str(exc)
        return {
            "adapter": "kingdee",
            "vendor": "Kingdee K3Cloud WebAPI",
            "configured": configured,
            "connected": connected,
            "endpoint": self.base_url or "(unconfigured)",
            "acct_id": self.acct_id,
            "lcid": self.lcid,
            **({"error": error_msg} if error_msg else {}),
        }

    def query_inventory(
        self,
        keyword: str = "",
        warehouse: str = "",
        low_stock_only: bool = False,
    ) -> list[dict[str, Any]]:
        filters: list[str] = []
        if keyword.strip():
            kw = _escape_k3_filter(keyword)
            filters.append(f"(FMaterialId.FNumber LIKE '%{kw}%' OR FMaterialId.FName LIKE '%{kw}%')")
        if warehouse.strip():
            wh = _escape_k3_filter(warehouse)
            filters.append(f"FStockId.FName LIKE '%{wh}%'")
        field_keys = [
            "FMaterialId.FNumber",
            "FMaterialId.FName",
            "FStockId.FName",
            "FBaseQty",
            "FAVBQty",
            "FMinStockQty",
        ]
        rows = self._execute_bill_query("STK_Inventory", field_keys, " AND ".join(filters))
        items: list[dict[str, Any]] = []
        for r in rows:
            on_hand = _to_float(r.get("FBaseQty"))
            available = _to_float(r.get("FAVBQty"))
            safety = _to_float(r.get("FMinStockQty"))
            low_stock = safety > 0 and (available < safety or on_hand < safety)
            if low_stock_only and not low_stock:
                continue
            items.append(
                {
                    "material_code": str(r.get("FMaterialId.FNumber") or ""),
                    "material_name": str(r.get("FMaterialId.FName") or ""),
                    "warehouse_name": str(r.get("FStockId.FName") or ""),
                    "on_hand_qty": on_hand,
                    "available_qty": available,
                    "safety_stock_qty": safety,
                    "low_stock": low_stock,
                    "source_form": "STK_Inventory",
                }
            )
        return items

    def query_sales_orders(
        self,
        status: str = "",
        customer: str = "",
        overdue_only: bool = False,
    ) -> list[dict[str, Any]]:
        filters: list[str] = []
        if status.strip():
            st_raw = status.strip()
            code = _DOC_STATUS_REVERSE.get(st_raw, st_raw)
            filters.append(f"FDocumentStatus = '{_escape_k3_filter(code)}'")
        if customer.strip():
            filters.append(f"FCustId.FName LIKE '%{_escape_k3_filter(customer)}%'")

        field_keys = [
            "FBillNo",
            "FDate",
            "FCustId.FName",
            "FDocumentStatus",
            "FAllAmount",
            "FDeliveryDate",
            "FCloseStatus",
        ]
        rows = self._execute_bill_query("SAL_SaleOrder", field_keys, " AND ".join(filters))
        today = self._today_fn()
        items: list[dict[str, Any]] = []
        for r in rows:
            raw_status = str(r.get("FDocumentStatus") or "")
            close_status = str(r.get("FCloseStatus") or "")
            due_str = str(r.get("FDeliveryDate") or "")[:10]
            due_dt = parse_iso_date(due_str)
            is_closed = close_status.upper() == "B" or close_status == "已关闭"
            overdue = bool(due_dt is not None and due_dt < today and not is_closed)
            if overdue_only and not overdue:
                continue
            items.append(
                {
                    "bill_no": str(r.get("FBillNo") or ""),
                    "order_date": str(r.get("FDate") or "")[:10],
                    "customer_name": str(r.get("FCustId.FName") or ""),
                    "status": _DOC_STATUS_MAP.get(raw_status, raw_status),
                    "status_code": raw_status,
                    "amount": _to_float(r.get("FAllAmount")),
                    "delivery_due_date": due_str,
                    "close_status": close_status,
                    "overdue": overdue,
                    "source_form": "SAL_SaleOrder",
                }
            )
        return items

    def query_purchase_orders(
        self,
        status: str = "",
        supplier: str = "",
    ) -> list[dict[str, Any]]:
        filters: list[str] = []
        if status.strip():
            st_raw = status.strip()
            code = _DOC_STATUS_REVERSE.get(st_raw, st_raw)
            filters.append(f"FDocumentStatus = '{_escape_k3_filter(code)}'")
        if supplier.strip():
            filters.append(f"FSupplierId.FName LIKE '%{_escape_k3_filter(supplier)}%'")

        field_keys = [
            "FBillNo",
            "FDate",
            "FSupplierId.FName",
            "FDocumentStatus",
            "FAllAmount",
        ]
        rows = self._execute_bill_query("PUR_PurchaseOrder", field_keys, " AND ".join(filters))
        items: list[dict[str, Any]] = []
        for r in rows:
            raw_status = str(r.get("FDocumentStatus") or "")
            items.append(
                {
                    "bill_no": str(r.get("FBillNo") or ""),
                    "order_date": str(r.get("FDate") or "")[:10],
                    "supplier_name": str(r.get("FSupplierId.FName") or ""),
                    "status": _DOC_STATUS_MAP.get(raw_status, raw_status),
                    "status_code": raw_status,
                    "amount": _to_float(r.get("FAllAmount")),
                    "source_form": "PUR_PurchaseOrder",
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

        filters: list[str] = []
        if counterparty.strip():
            filters.append(f"FCONTACTUNIT.FName LIKE '%{_escape_k3_filter(counterparty)}%'")
        filter_str = " AND ".join(filters)

        field_keys = [
            "FBillNo",
            "FCONTACTUNIT.FName",
            "FENDDATE_H",
            "FALLAMOUNTFOR",
            "FNOTWRITTENOFFAMOUNTFOR",
        ]
        today = self._today_fn()
        items: list[dict[str, Any]] = []

        targets: list[tuple[str, str]] = []
        if wanted in ("all", "ar"):
            targets.append(("AR", "AR_receivable"))
        if wanted in ("all", "ap"):
            targets.append(("AP", "AP_Payable"))

        for kind_tag, form_id in targets:
            rows = self._execute_bill_query(form_id, field_keys, filter_str)
            for r in rows:
                due_str = str(r.get("FENDDATE_H") or "")[:10]
                due_dt = parse_iso_date(due_str)
                unsettled = _to_float(r.get("FNOTWRITTENOFFAMOUNTFOR"))
                overdue_days = 0
                if due_dt is not None and unsettled > 0 and due_dt < today:
                    overdue_days = (today - due_dt).days
                items.append(
                    {
                        "bill_no": str(r.get("FBillNo") or ""),
                        "kind": kind_tag,
                        "counterparty_name": str(r.get("FCONTACTUNIT.FName") or ""),
                        "due_date": due_str,
                        "total_amount": _to_float(r.get("FALLAMOUNTFOR")),
                        "unsettled_amount": unsettled,
                        "overdue_days": overdue_days,
                        "overdue": overdue_days > 0,
                        "status": "已核销" if unsettled <= 0 else "未核销",
                        "source_form": form_id,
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

        model: dict[str, Any] = {
            "FID": 0,
            "FBillTypeID": {"FNUMBER": "SQD01_SYS"},
            "FApplicationDate": self._today_fn().isoformat(),
            "FNote": clean_reason,
            "FEntity": [
                {
                    "FMaterialId": {"FNumber": code},
                    "FReqQty": float(qty),
                    "FArrivalDate": need_date.strip()[:10],
                    "FEntryNote": clean_reason,
                }
            ],
        }
        if requester.strip():
            model["FApplicantId"] = {"FName": requester.strip()}

        # 严格只保存草稿：IsAutoSubmitAndAudit 必须为 False，绝不自动提交/审核。
        payload = {
            "formid": "PUR_Requisition",
            "data": {
                "NeedUpDateFields": [],
                "NeedReturnFields": ["FBillNo", "FID"],
                "IsDeleteEntry": "true",
                "SubSystemId": "",
                "IsVerifyBaseDataField": "false",
                "IsEntryBatchFill": "true",
                "ValidateFlag": "true",
                "NumberSearch": "true",
                "IsAutoAdjustField": "false",
                "IsAutoSubmitAndAudit": False,
                "Model": model,
            },
        }
        resp = self._post_authed(_SAVE_PATH, payload)
        result = resp.get("Result") if isinstance(resp, dict) else {}
        rs = result.get("ResponseStatus") if isinstance(result, dict) else {}
        success_entities = rs.get("SuccessEntitys") if isinstance(rs, dict) else []
        bill_no = ""
        if isinstance(result, dict) and result.get("Number"):
            bill_no = str(result["Number"])
        elif isinstance(success_entities, list) and success_entities and isinstance(success_entities[0], dict):
            bill_no = str(success_entities[0].get("Number") or success_entities[0].get("BillNo") or "")

        return {
            "bill_no": bill_no,
            "material_code": code,
            "qty": float(qty),
            "need_date": need_date.strip()[:10],
            "reason": clean_reason,
            "requester": requester.strip() or "WeKnora Agent",
            "status": "draft_saved_pending_erp_audit",
            "auto_audited": False,
            "adapter": "kingdee",
            "source_form": "PUR_Requisition",
            "message": "金蝶采购申请单草稿已保存（未提交自动审核），请前往金蝶云星空审批中心核准。",
        }
