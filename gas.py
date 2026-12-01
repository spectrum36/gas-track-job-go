from pathlib import Path
import sqlite3
import requests
import os
import getpass
from dotenv import load_dotenv

load_dotenv()

#initalize sqlite
curr_dir = Path(__file__).resolve().parent
conn = sqlite3.connect(curr_dir / 'gas.db')
cursor = conn.cursor()
def makeTables(x):
    cursor.execute(f'CREATE TABLE IF NOT EXISTS {x} (id INTEGER PRIMARY KEY AUTOINCREMENT, currPrice FLOAT32)')
    if cursor.execute(f'SELECT * FROM {x}').fetchone() == None:
        cursor.execute(f'INSERT INTO {x} (currPrice) VALUES (999)')
        conn.commit()
        cursor.execute(f'SELECT * FROM {x}')
        print(cursor.fetchall())

makeTables('diesel')
makeTables('unleaded')

# whether or not to use ntfy's public server, if not use ntfyUrl
pub = False 

lat = 44.512947
long = -87.960007
lim = 1

# params to grab local stores
params = {
    'latitude': lat,
    'longitude': long,
    'limit': lim
}

# send notification
def notify (msg, x):
    if x == True:
        requests.post(os.getenv("PUB_URL"), data=msg.encode(encoding='utf-8'))
    else:
        requests.post(os.getenv("NTFY_URL"), data=msg.encode(encoding='utf-8'))

# grab store
req = requests.get("https://api.kwiktrip.com/api/stores/nearby", params=params)

if req.status_code != 200:
    notify(f"gas-shit stores request failed, status code:{req.status_code}", False)

stores = req.json()["stores"]

# grab gas prices from store
store = stores[0]['id']

req = requests.get(f"https://api.kwiktrip.com/api/location/store/information/{store}")

if req.status_code != 200:
    notify(f"gas-shit store data request failed, status code:{req.status_code}", False)

storedata = req.json()

fuel = storedata['fuel']
    
prices = [fuel[0]['currentPrice'], fuel[4]['currentPrice']]

def priceCheck (lowPrice, name):
    #grabCurrPrice
    result = cursor.execute(f'SELECT * FROM {name}').fetchone()
    # core logic, checks if the lowest price is higher or lower, notifies if lower, sets a time 24hrs in the future if higher, notifies if price is higher and the 24hr time has passed, does nothing if price is the same
    
    if lowPrice < result[1]:
        cursor.execute(f'UPDATE {name} SET currPrice = {lowPrice} WHERE id = {result[0]}')
        notify(f"lower {name} price: ${str(lowPrice)}", pub)
    elif lowPrice > result[1]:
        cursor.execute(f'UPDATE {name} SET currPrice = {lowPrice} WHERE id = {result[0]}')
        notify(f"raise {name} price: ${str(lowPrice)}", pub)
    
    conn.commit()

priceCheck(prices[0], "unleaded")

priceCheck(prices[1], "diesel")
