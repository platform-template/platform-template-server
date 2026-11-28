"""Check actual service health endpoints inside the isolated Docker network."""

from concurrent.futures import ThreadPoolExecutor
from urllib.request import urlopen

SERVICES = [
    "auth-service",
    "identity-service",
    "identity-message-handler",
    "session-service",
    "session-message-handler",
    "authz-service",
    "inventory-service",
    "inventory-message-handler",
    "recipes-service",
    "recipes-message-handler",
    "mealplanner-service",
    "mealplanner-message-handler",
    "shopping-service",
    "shopping-message-handler",
    "access-service",
    "access-message-handler",
    "audit-service",
    "audit-message-handler",
    "notifications-service",
    "notifications-message-handler",
    "bff-service",
    "bff-message-handler",
]

def check(url):
    with urlopen(url, timeout=3) as response:
        if response.status != 204:
            raise RuntimeError(f"{url}: unexpected status {response.status}")


if __name__ == "__main__":
    urls = [f"http://{service}:8082/healthz" for service in SERVICES]
    urls.append("http://gateway:15000/readyz")
    with ThreadPoolExecutor(max_workers=8) as executor:
        list(executor.map(check, urls))
