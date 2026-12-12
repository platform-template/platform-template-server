#!/usr/bin/env python3

import argparse
from concurrent.futures import ThreadPoolExecutor
import datetime as dt
from http.cookies import SimpleCookie
import json
import os
from pathlib import Path
import re
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid
from zoneinfo import ZoneInfo


ROOT = Path(__file__).resolve().parent
PRODUCTS = "/inventory/api/public/v1/products"
INVENTORIES = "/inventory/api/public/v1/inventories"
RECIPES = "/recipes/api/public/v1/recipes"
LISTS = "/shopping/api/public/v1/shopping-lists"
PLANS = "/mealplanner/api/public/v1/meal-plans"
SUBSCRIPTIONS = "/subscription/api/public/v1/subscriptions"


class SeedError(Exception):
    pass


class HTTPStatusError(SeedError):
    def __init__(self, method, path, expected, status):
        super().__init__(f"{method} {path}: expected HTTP {expected}, got {status}")
        self.status = status


def require(condition, message):
    if not condition:
        raise SeedError(message)


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


class Client:
    def __init__(self, base):
        self.base = base
        self.opener = urllib.request.build_opener(
            urllib.request.ProxyHandler({}),
            NoRedirect(),
        )
        self.id = None
        self.session = None

    def call(self, method, path, body=None, expected=200):
        headers = {"Accept": "application/json", "Origin": self.base}
        if self.session:
            headers["Cookie"] = self.session
        data = None
        if body is not None:
            data = json.dumps(body, ensure_ascii=False).encode("utf-8")
            headers["Content-Type"] = "application/json"
        request = urllib.request.Request(
            self.base + path, data=data, headers=headers, method=method,
        )
        try:
            with self.opener.open(request, timeout=20) as response:
                status, raw = response.status, response.read()
                if path == "/api/v1/auth/login" and status == 204:
                    cookies = SimpleCookie()
                    for value in response.headers.get_all("Set-Cookie", []):
                        cookies.load(value)
                    require("session" in cookies, "Login returned no session cookie")
                    self.session = "session=" + cookies["session"].coded_value
        except urllib.error.HTTPError as error:
            status, raw = error.code, error.read()
        except (urllib.error.URLError, TimeoutError) as error:
            raise SeedError(f"{method} {path}: {error}") from error
        if status != expected:
            raise HTTPStatusError(method, path, expected, status)
        return json.loads(raw) if raw else None

    def get(self, path):
        return self.call("GET", path)

    def post(self, path, body=None, expected=201):
        return self.call("POST", path, body, expected)

    def login(self, login, password):
        self.post("/api/v1/auth/login", {"login": login, "password": password}, 204)
        self.id = self.get("/api/v1/identity/me")["userId"]


def wait_for(client, path, predicate, description, timeout=45, allow_not_found=False):
    deadline = time.monotonic() + timeout
    while True:
        try:
            result = client.get(path)
        except HTTPStatusError as error:
            if not allow_not_found or error.status != 404:
                raise
        else:
            if predicate(result):
                return result
        if time.monotonic() >= deadline:
            raise SeedError(f"Timed out: {description} ({path})")
        time.sleep(0.25)


def query(path, **params):
    return path + "?" + urllib.parse.urlencode(params)


def stable_id(namespace, label):
    return str(uuid.uuid5(uuid.NAMESPACE_URL, f"ugolok-demo/{namespace}/{label}"))


def shortage_map(item, products):
    by_id = {value: key for key, value in products.items()}
    return {by_id[line["productId"]]: line["quantity"] for line in item.get("shortages", [])}


def login_name(namespace, key):
    return key if namespace == "demo" else f"{namespace}_{key}"


def resource_name(namespace, name):
    return f"[{namespace}] {name}"


def members(owner, path, users, roles):
    for key, role in roles.items():
        owner.post(path + "/members", {"userId": users[key].id, "role": role}, 204)


def load_fixture():
    return json.loads((ROOT / "demo.json").read_text(encoding="utf-8"))


def validate_fixture(data):
    users, products = data["users"], data["products"]
    inventories, recipes = data["inventories"], data["recipes"]
    require(len({name.casefold() for name, _ in products.values()}) == len(products),
            "Duplicate product names")
    for name, unit in products.values():
        require(bool(name) and unit in {"g", "ml", "pcs"}, "Invalid product")
    stocks = {}
    for key, spec in inventories.items():
        require(spec["owner"] in users, f"Unknown inventory owner: {key}")
        require(all(p in products and type(q) is int and q >= 0
                    for p, q in spec["stocks"].items()), f"Invalid stock: {key}")
        stocks[key] = dict(spec["stocks"])
    for key, spec in recipes.items():
        require(spec["owner"] in users and spec["servings"] > 0 and spec["steps"],
                f"Invalid recipe: {key}")
        require(all(p in products and type(q) is int and q > 0
                    for p, q in spec["ingredients"].items()), f"Invalid ingredients: {key}")

    def check_members(spec, key):
        require(spec["owner"] in users, f"Unknown owner: {key}")
        for member, role in spec.get("members", {}).items():
            require(member in users and member != spec["owner"] and role in {"editor", "viewer"},
                    f"Invalid member: {key}/{member}")

    def purchase(stock, actor, inventory, product, quantity, owner):
        spec = inventories[inventory]
        require(actor in users and product in products and quantity > 0, "Invalid purchase")
        require(actor == spec["owner"] or spec["members"].get(actor) == "editor",
                f"Purchase actor has no inventory edit access: {actor}/{inventory}")
        require(owner in users, "Invalid list owner")
        stock[inventory][product] = stock[inventory].get(product, 0) + quantity

    for key, spec in inventories.items():
        check_members(spec, key)
    for key, spec in data["lists"].items():
        check_members(spec, key)
        all_paid = True
        for demand in spec["demands"]:
            product = demand["product"]
            require(product in products and demand["quantity"] > 0, f"Invalid demand: {key}")
            total = 0
            for entry in demand.get("purchases", []):
                actor = entry["actor"]
                require(actor == spec["owner"] or spec["members"].get(actor) == "editor",
                        f"Invalid purchase actor for {key}")
                purchase(stocks, actor, entry["inventory"], product, entry["quantity"], spec["owner"])
                total += entry["quantity"]
            require(total <= demand["quantity"], f"Overpurchase in {key}")
            all_paid &= total == demand["quantity"]
        require(all_paid == spec["completed"], f"Wrong completed flag: {key}")

    expected = {}
    reserved = {}
    for key, plan in data["plans"].items():
        check_members(plan, key)
        require(plan["inventories"] and len(set(plan["inventories"])) == len(plan["inventories"]),
                f"Invalid inventory selection: {key}")
        for inventory in plan["inventories"]:
            spec = inventories[inventory]
            require(plan["owner"] == spec["owner"],
                    f"Plan owner must own inventory: {key}/{inventory}")
        seen = set()
        for item in plan["items"]:
            require(item["key"] not in seen, f"Duplicate meal key: {key}/{item['key']}")
            seen.add(item["key"])
            dt.time.fromisoformat(item["time"])
            require(type(item["day"]) is int and 0 <= item["day"] < data["calendarWeeks"] * 7, "Invalid day offset")
            if "recipe" in item:
                recipe = recipes[item["recipe"]]
                servings = item["servings"]
                require(servings > 0, "Invalid serving count")
                ingredients = {
                    p: (q * servings + recipe["servings"] - 1) // recipe["servings"]
                    for p, q in recipe["ingredients"].items()
                }
            else:
                ingredients = {item["product"]: item["quantity"]}
            allocations = {}
            missing = {}
            for product, quantity in ingredients.items():
                require(product in products and quantity > 0, "Invalid meal quantity")
                remaining = quantity
                for inventory in plan["inventories"]:
                    available = stocks[inventory].get(product, 0) - reserved.get((inventory, product), 0)
                    take = min(remaining, available)
                    if take:
                        allocations[(inventory, product)] = take
                    remaining -= take
                if remaining:
                    missing[product] = remaining
            require(missing == item.get("shortages", {}), f"Wrong initial shortage: {key}/{item['key']}")
            for entry in item.get("purchases", []):
                product, quantity = entry["product"], entry["quantity"]
                inventory = entry["inventory"]
                require(inventory in plan["inventories"] and 0 < quantity <= missing.get(product, 0),
                        f"Invalid shortage purchase: {key}/{item['key']}")
                purchase(stocks, entry["actor"], inventory, product, quantity, plan["owner"])
                allocations[(inventory, product)] = allocations.get((inventory, product), 0) + quantity
                missing[product] -= quantity
                if not missing[product]:
                    del missing[product]
            require(missing == item.get("afterPurchases", item.get("shortages", {})),
                    f"Wrong final shortage: {key}/{item['key']}")
            action = item.get("action")
            state = "missing" if missing else "ready"
            if action:
                require(state == "ready" and action in {"completion", "cancellation"},
                        f"Invalid terminal action: {key}/{item['key']}")
                state = "completed" if action == "completion" else "cancelled"
            require(state == item["state"], f"Wrong meal state: {key}/{item['key']}")
            for (inventory, product), quantity in allocations.items():
                if action == "completion":
                    stocks[inventory][product] -= quantity
                elif action != "cancellation":
                    reserved[(inventory, product)] = reserved.get((inventory, product), 0) + quantity
            expected[(key, item["key"])] = state
    return expected


def seed(data, base, namespace, week, admin_login, admin_password, password):
    admin = Client(base)
    admin.login(admin_login, admin_password)
    require(admin.get("/api/v1/authz/grants/me")["superuser"], "An existing Superuser is required")

    for key in data["users"]:
        login = login_name(namespace, key)
        page = admin.get(query("/api/v1/identity/users", search=login, limit=100))
        require(not page["hasNext"], f"Too many directory matches for {login}")
        require(not any(user["login"].casefold() == login.casefold() for user in page["users"]),
                f"Account {login} already exists. This batch will not be reapplied.")

    products = {}
    to_create = {}
    for key, (name, unit) in data["products"].items():
        page = admin.get(query(PRODUCTS, search=name, limit=100, offset=0))["products"]
        require(len(page) < 100, f"Too many catalog matches for {name}")
        matches = [product for product in page if product["name"].casefold() == name.casefold()]
        require(len(matches) <= 1, f"Ambiguous catalog product: {name}")
        if matches:
            require(matches[0]["unit"] == unit, f"Catalog unit mismatch: {name}")
            products[key] = matches[0]["id"]
        else:
            to_create[key] = (name, unit)

    users = {}
    print("Creating demo users and global grants", flush=True)
    for key, spec in data["users"].items():
        login = login_name(namespace, key)
        client = Client(base)
        registered = client.post("/api/v1/auth/register", {
            "firstName": spec["firstName"], "lastName": spec["lastName"],
            "login": login, "email": f"{login}@example.com", "password": password,
        })
        client.login(login, password)
        require(client.id == registered["userId"], f"Registration identity mismatch: {login}")
        users[key] = client
        print(f"  {login} ({client.id})", flush=True)
        for module in spec["modules"]:
            admin.post("/api/v1/authz/grants", {
                "target_user_id": client.id, "module_key": module,
            }, 204)

    def create_subscription(key, state):
        client = users[key]
        subscription_id = stable_id(namespace, f"subscription/{key}")
        path = SUBSCRIPTIONS + "/" + subscription_id
        client.post(SUBSCRIPTIONS, {"id": subscription_id}, 202)
        wait_for(client, path, lambda result: result["status"] == "pending_payment",
                 f"subscription {key} pending", allow_not_found=True)
        if state in {"active", "declined"}:
            admin.post(f"/subscription/api/public/v1/users/{client.id}/subscriptions/{subscription_id}/payment",
                       {"approved": state == "active"}, 202)
        elif state == "cancelled":
            client.post(path + "/cancel", expected=202)
        wait_for(client, path, lambda result: result["status"] == state, f"subscription {key} {state}")

    print("Activating subscriptions through Temporal", flush=True)
    for key, spec in data["users"].items():
        if spec.get("subscription") == "active":
            create_subscription(key, "active")
            grants = users[key].get("/api/v1/authz/grants/me")["grants"]
            require({grant["module_key"] for grant in grants} == {
                "inventory", "recipes", "shopping", "mealplanner",
            }, f"Missing subscription access: {key}")

    print("Preparing catalog", flush=True)
    for key, (name, unit) in to_create.items():
        products[key] = admin.post(PRODUCTS, {"name": name, "unit": unit})["id"]
    print(f"  {len(to_create)} created, {len(products) - len(to_create)} reused", flush=True)

    inventories = {}
    print("Creating inventories and stock", flush=True)
    for key, spec in data["inventories"].items():
        owner = users[spec["owner"]]
        path = INVENTORIES + "/" + owner.post(INVENTORIES, {
            "name": resource_name(namespace, spec["name"]),
        })["id"]
        inventories[key] = path.rsplit("/", 1)[1]
        members(owner, path, users, spec["members"])
        for product, quantity in spec["stocks"].items():
            stock_path = path + "/stocks/" + products[product]
            owner.post(stock_path)
            if quantity:
                owner.post(stock_path + "/add", {"quantity": quantity}, 204)
        print(f"  {spec['name']}", flush=True)

    recipes = {}
    print("Creating recipes", flush=True)
    for key, spec in data["recipes"].items():
        owner = users[spec["owner"]]
        recipe = owner.post(RECIPES, {
            "name": resource_name(namespace, spec["name"]),
            "description": spec["description"],
            "instructions": "\n".join(spec["steps"]),
            "steps": spec["steps"],
            "servings": spec["servings"],
            "ingredients": [{"productId": products[p], "quantity": q}
                            for p, q in spec["ingredients"].items()],
        })
        recipes[key] = recipe["id"]
        members(owner, RECIPES + "/" + recipe["id"], users, spec["members"])

    def buy(path, entry, label, automatic=False):
        actor = users[entry["actor"]]
        operation = stable_id(namespace, label)
        actor.post(path + "/purchases", {
            "operationId": operation,
            "inventoryId": inventories[entry["inventory"]],
            "quantity": entry["quantity"],
        }, 202)
        wait_for(actor, path + "/purchases", lambda result: any(
            purchase["operationId"] == operation and purchase["status"] == "replenished"
            and (not automatic or purchase["allocationStatus"] == "resolved")
            for purchase in result["purchases"]
        ), f"purchase {label}")

    print("Creating manual shopping lists and purchase history", flush=True)
    manual_lists = {}
    def create_manual_list(entry):
        key, spec = entry
        owner = users[spec["owner"]]
        list_id = owner.post(LISTS, {"name": resource_name(namespace, spec["name"])})["id"]
        path = LISTS + "/" + list_id
        members(owner, path, users, spec["members"])
        for index, demand in enumerate(spec["demands"]):
            result = owner.post(path + "/demands", {
                "productId": products[demand["product"]],
                "quantity": demand["quantity"],
                "operationId": stable_id(namespace, f"manual/{key}/{index}"),
            })
            for purchase_index, entry in enumerate(demand.get("purchases", [])):
                buy(path + "/demands/" + result["id"], entry,
                    f"purchase/{key}/{index}/{purchase_index}")
            remaining = demand["quantity"] - sum(p["quantity"] for p in demand.get("purchases", []))
            demand_id = result["id"]
            wait_for(owner, path + "/demands", lambda response: any(
                line["id"] == demand_id and line["remaining"] == remaining and line["pending"] == 0
                for line in response["demands"]
            ), f"manual demand {key}/{index}")
        wait_for(owner, LISTS, lambda result: any(
            line["id"] == list_id and line.get("completed", False) == spec["completed"]
            for line in result["lists"]
        ), f"shopping list {key} completion")
        return key, list_id

    with ThreadPoolExecutor(max_workers=3) as executor:
        manual_lists.update(executor.map(create_manual_list, data["lists"].items()))

    print("Creating plans and executing meal sagas", flush=True)
    plans = {}
    meal_ids = {}
    weekly_lists = {}
    zone = ZoneInfo(data["timeZone"])
    def create_owner_plans(entries):
        owner_plans = {}
        owner_meals = {}
        owner_weekly_lists = {}
        for key, spec in entries:
            owner = users[spec["owner"]]
            plan = owner.post(PLANS, {
                "name": resource_name(namespace, spec["name"]),
                "inventoryIds": [inventories[inventory] for inventory in spec["inventories"]],
                "timeZone": data["timeZone"],
            })
            owner_plans[key] = plan["id"]
            path = PLANS + "/" + plan["id"]
            members(owner, path, users, spec["members"])
            for item in spec["items"]:
                scheduled = dt.datetime.combine(
                    week + dt.timedelta(days=item["day"]), dt.time.fromisoformat(item["time"]), zone,
                )
                payload = {"scheduledAt": scheduled.isoformat()}
                if "recipe" in item:
                    payload.update(kind="dish", recipeId=recipes[item["recipe"]], servings=item["servings"])
                else:
                    payload.update(kind="product", productId=products[item["product"]], quantity=item["quantity"])
                created = owner.post(path + "/items", payload)
                require(not created.get("shoppingListId"), "New weekly meal already has a shopping list")
                item_path = path + "/items/" + created["id"]
                owner_meals[(key, item["key"])] = created["id"]
                shortage = item.get("shortages", {})
                initial = wait_for(owner, item_path, lambda result: (
                    result["state"] == ("missing" if shortage else "ready")
                    and shortage_map(result, products) == shortage
                    and bool(result.get("shoppingListId")) == bool(shortage)
                ), f"initial meal {key}/{item['key']}")
                if shortage:
                    list_id = initial["shoppingListId"]
                    week_key = (key, item["day"] // 7)
                    if week_key not in owner_weekly_lists:
                        require(list_id not in owner_weekly_lists.values(), "Different weeks share a shopping list")
                        owner_weekly_lists[week_key] = list_id
                    else:
                        require(owner_weekly_lists[week_key] == list_id, "Same week did not reuse its shopping list")
                    demand_path = LISTS + "/" + list_id + "/demands"
                    for index, entry in enumerate(item.get("purchases", [])):
                        product_id = products[entry["product"]]
                        response = wait_for(owner, demand_path, lambda result: any(
                            demand["productId"] == product_id and demand["automatic"]
                            and not demand["cancelled"] and demand["remaining"] == shortage[entry["product"]]
                            for demand in result["demands"]
                        ), f"automatic demand {key}/{item['key']}")
                        matches = [demand for demand in response["demands"]
                                   if demand["productId"] == product_id and demand["automatic"]
                                   and not demand["cancelled"] and demand["remaining"] == shortage[entry["product"]]]
                        require(len(matches) == 1, "Ambiguous automatic demand")
                        buy(demand_path + "/" + matches[0]["id"], entry,
                            f"automatic/{key}/{item['key']}/{index}", automatic=True)
                if item.get("action"):
                    owner.post(item_path + "/" + item["action"], expected=204)
                expected_shortage = item.get("afterPurchases", shortage)
                wait_for(owner, item_path, lambda result: (
                    result["state"] == item["state"]
                    and shortage_map(result, products) == expected_shortage
                    and bool(result.get("shoppingListId")) == bool(shortage)
                ), f"final meal {key}/{item['key']}")
                print(f"  {spec['name']} / {scheduled:%d.%m %H:%M}: {item['key']} -> {item['state']}", flush=True)
        return owner_plans, owner_meals, owner_weekly_lists

    plan_groups = {}
    for key, spec in data["plans"].items():
        plan_groups.setdefault(spec["owner"], []).append((key, spec))
    with ThreadPoolExecutor(max_workers=3) as executor:
        for new_plans, new_meals, new_lists in executor.map(create_owner_plans, plan_groups.values()):
            require(not set(weekly_lists.values()) & set(new_lists.values()), "Different plans share a weekly list")
            plans.update(new_plans)
            meal_ids.update(new_meals)
            weekly_lists.update(new_lists)

    expected_lists = {key: {} for key in users}
    for key, list_id in manual_lists.items():
        spec = data["lists"][key]
        expected_lists[spec["owner"]][list_id] = "owner"
        for member, role in spec["members"].items():
            expected_lists[member][list_id] = role
    for (key, _), list_id in weekly_lists.items():
        spec = data["plans"][key]
        expected_lists[spec["owner"]][list_id] = "owner"
        for member, role in spec["members"].items():
            expected_lists[member][list_id] = role
    for key, client in users.items():
        if data["users"][key].get("subscription") == "active" or "shopping" in data["users"][key]["modules"]:
            actual = {item["id"]: item["role"] for item in client.get(LISTS)["lists"]}
            if actual != expected_lists[key]:
                labels = {list_id: list_key for list_key, list_id in manual_lists.items()}
                labels.update({list_id: f"{plan_key}/week-{week_index}"
                               for (plan_key, week_index), list_id in weekly_lists.items()})
                describe = lambda grants: {
                    labels.get(list_id, list_id): role for list_id, role in sorted(grants.items())
                }
                missing = {list_id: role for list_id, role in expected_lists[key].items()
                           if actual.get(list_id) != role}
                extra = {list_id: role for list_id, role in actual.items()
                         if list_id not in expected_lists[key]}
                changed = {labels.get(list_id, list_id): {"expected": role, "actual": actual.get(list_id)}
                           for list_id, role in expected_lists[key].items()
                           if list_id in actual and actual[list_id] != role}
                require(False, f"Shopping ACL mismatch: {key}; missing/changed={describe(missing)}; "
                        f"changed={changed}; extra={describe(extra)}")
    users["anna_volkova"].call("GET", PLANS + "/" + plans["elena_romanova_main"], expected=404)
    users["pavel_morozov"].call("PATCH", PLANS + "/" + plans["vera_morozova_main"], {"name": "forbidden"}, expected=404)
    start = dt.datetime.combine(week, dt.time.min, zone)
    end = start + dt.timedelta(weeks=data["calendarWeeks"])
    for key, spec in data["plans"].items():
        owner = users[spec["owner"]]
        calendar = owner.get(query(PLANS + "/" + plans[key] + "/items",
                                   **{"from": start.isoformat(), "to": end.isoformat()}))
        expected = {meal_ids[(key, item["key"])]: item["state"] for item in spec["items"]}
        require({item["id"]: item["state"] for item in calendar["items"]} == expected,
                f"Calendar projection mismatch: {key}")

    print("Creating non-active subscriptions", flush=True)
    for key, spec in sorted(data["users"].items(), key=lambda pair: pair[1].get("subscription") == "pending_payment"):
        state = spec.get("subscription")
        if state and state != "active":
            create_subscription(key, state)
    for key, spec in data["users"].items():
        if spec.get("subscription") != "active":
            require(not users[key].get("/api/v1/authz/grants/me")["grants"],
                    f"Unexpected access for {key}")
        else:
            wait_for(users[key], SUBSCRIPTIONS + "/" + stable_id(namespace, f"subscription/{key}"),
                     lambda result: result["status"] == "active", f"subscription {key} active")
    print("SEED_OK: users, catalog, inventories, recipes, purchases and meal states verified", flush=True)


def main():
    parser = argparse.ArgumentParser(description="Populate local Ugolok demo data through its public Gateway")
    parser.add_argument("--apply", action="store_true", help="Actually write to a local Gateway")
    parser.add_argument("--url", default="http://127.0.0.1", help="Local Gateway HTTP origin")
    parser.add_argument("--namespace", default="demo", help="Prefix for demo logins and resource names")
    parser.add_argument("--week-start", type=dt.date.fromisoformat, help="Monday of the demo calendar")
    args = parser.parse_args()
    require(re.fullmatch(r"[a-z][a-z0-9-]{0,20}", args.namespace), "Invalid namespace")
    parsed = urllib.parse.urlsplit(args.url)
    require(parsed.scheme == "http" and parsed.hostname in {"127.0.0.1", "::1", "localhost"}
            and not parsed.username and not parsed.password and parsed.path in {"", "/"}
            and not parsed.query and not parsed.fragment, "Only a loopback HTTP Gateway origin is allowed")
    data = load_fixture()
    expected = validate_fixture(data)
    today = dt.datetime.now(ZoneInfo(data["timeZone"])).date()
    week = args.week_start or today - dt.timedelta(days=today.weekday() + 7)
    require(week.weekday() == 0, "--week-start must be a Monday")
    print(f"Demo batch {args.namespace}: {week.isoformat()} – {(week + dt.timedelta(days=data["calendarWeeks"] * 7 - 1)).isoformat()}")
    print(f"{len(data['users'])} users, {len(data['products'])} catalog products, "
          f"{len(data['inventories'])} inventories, {len(data['recipes'])} recipes, "
          f"{len(data['lists'])} manual lists, {len(data['plans'])} plans, {len(expected)} meals")
    if not args.apply:
        print("Preview only; no HTTP requests made. Pass --apply to populate.")
        for key, spec in data["users"].items():
            print(f"  {login_name(args.namespace, key)} — {spec['firstName']} {spec['lastName']}")
        print("Demo password (default): " + data["demoPassword"])
        for (plan, item), state in expected.items():
            print(f"  {plan}/{item}: {state}")
        return
    admin_login = os.environ.get("UGOLOK_ADMIN_LOGIN")
    admin_password = os.environ.get("UGOLOK_ADMIN_PASSWORD")
    password = os.environ.get("UGOLOK_SEED_PASSWORD", data["demoPassword"])
    require(admin_login and admin_password and password and len(password) >= 8,
            "Set UGOLOK_ADMIN_LOGIN and UGOLOK_ADMIN_PASSWORD; demo password must be at least 8 characters")
    require(password != admin_password, "Use a separate demo password, not the administrator password")
    seed(data, args.url.rstrip("/"), args.namespace, week, admin_login, admin_password, password)


if __name__ == "__main__":
    try:
        main()
    except (SeedError, KeyError, ValueError, OSError) as exc:
        print(f"Seed failed: {exc}", file=sys.stderr)
        print("No automatic rollback. Inspect existing demo data before another apply.", file=sys.stderr)
        sys.exit(1)
