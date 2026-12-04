package main

import (
	"encoding/json"
	"fmt"
	flag "github.com/spf13/pflag"
	"go.yaml.in/yaml/v4"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"math/rand/v2"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Store struct {
	gorm.Model
	True   int
	Kwik   int
	Unlead float32
	Diesel float32
}

type Notify struct {
	Store int
	Inst  string
	Fuel  string
	Price float32
}

type StoreData struct {
	Data []Fuel `json:"fuel"`
}

type Fuel struct {
	Price float32 `json:"currentPrice"`
	Name  string  `json:"type"`
}

type Cfg struct {
	PubUrl   string  `yaml:"pubUrl"`
	PrivUrl  string  `yaml:"privUrl"`
	AlertUrl string  `yaml:"alertUrl"`
	Db       string  `yaml:"db"`
	Debug    bool    `yaml:"debug"`
	Stores   [][]int `yaml:"stores"`
	UFloor   float32 `yaml:"unleadFloor"`
	DFloor   float32 `yaml:"dieselFloor"`
}

func getConfig(conf string) Cfg {
	data, err := os.ReadFile(conf)
	if err != nil {
		panic(err)
	}

	var c Cfg
	err = yaml.Unmarshal(data, &c)
	if err != nil {
		panic(err)
	}

	return c
}

func notify(msg string, url string) {
	client := http.Client{
		Timeout: 10 * time.Second,
	}

	req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader(msg))
	client.Do(req)
}

func notifyList(n []Notify, c Cfg) {
	var m string
	var url string
	for i := range n {
		m = fmt.Sprintf("%s %s price: $%.3f", n[i].Inst, n[i].Fuel, n[i].Price)
		if c.Debug {
			url = c.PrivUrl
			m = fmt.Sprintf("%s, store: %d", m, n[i].Store)
		} else {
			if n[i].Store == 820 {
				url = c.PubUrl
			} else {
				url = fmt.Sprintf("%s%d", c.PubUrl, n[i].Store)
			}
		}
		notify(m, url)
	}
}

func getStoreData(s [][]int, c Cfg) (map[int]map[string]float32, error) {
	var k []int
	for i := range s {
		k = append(k, s[i][1])
	}
	slices.Sort(k)
	k = slices.Compact(k)

	sd := make(map[int]map[string]float32)
	client := &http.Client{
		Timeout: 10 * time.Second,
	}
	var key string
	for i := range k {
		var p StoreData
		url := "https://api.kwiktrip.com/api/location/store/information/" + strconv.Itoa(k[i])
		req, _ := http.NewRequest(http.MethodGet, url, nil)

		r, err := client.Do(req)
		if err != nil {
			panic(err)
		}

		if r.StatusCode != http.StatusOK {
			notify("error grabbing store data", c.AlertUrl)
		}

		err = json.NewDecoder(r.Body).Decode(&p)

		sd[k[i]] = make(map[string]float32)

		for j := range p.Data {
			if strings.Contains(p.Data[j].Name, "DIESEL #2") {
				key = "diesel"
			} else if strings.Contains(p.Data[j].Name, "UNLEADED 87") {
				key = "unlead"
			} else {
				key = ""
			}

			if key != "" {
				sd[k[i]][key] = p.Data[j].Price
			}
		}
	}

	return sd, nil
}

func priceCheck(sd map[int]map[string]float32, db *gorm.DB, c Cfg) ([]Notify, error) {
	var n []Notify
	var currUnlead float32
	var currDiesel float32
	for i := range c.Stores {
		var store Store

		currUnlead = sd[c.Stores[i][1]]["unlead"]
		currDiesel = sd[c.Stores[i][1]]["diesel"]

		result := db.Where("true = ?", c.Stores[i][0]).Limit(1).Find(&store)
		if result.Error != nil {
			return n, result.Error
		}

		if result.RowsAffected > 0 {
			db.First(&store, "true = ?", c.Stores[i][0])

			if currUnlead != store.Unlead && currUnlead >= c.UFloor{
				if currUnlead < store.Unlead {
					n = append(n, Notify{Store: c.Stores[i][0], Inst: "lower", Fuel: "unlead", Price: currUnlead})
				} else if currUnlead > store.Unlead {
					n = append(n, Notify{Store: c.Stores[i][0], Inst: "raise", Fuel: "unlead", Price: currUnlead})
				}

				if !c.Debug {
					db.Model(&store).Update("unlead", currUnlead)
				}
			}

			if currDiesel != store.Diesel && currDiesel >= c.DFloor{
				if currDiesel < store.Diesel {
					n = append(n, Notify{Store: c.Stores[i][0], Inst: "lower", Fuel: "diesel", Price: currDiesel})
				} else if currDiesel > store.Diesel {
					n = append(n, Notify{Store: c.Stores[i][0], Inst: "raise", Fuel: "diesel", Price: currDiesel})
				}

				if !c.Debug {
					db.Model(&store).Update("diesel", currDiesel)
				}
			}
		} else {
			db.Create(&Store{True: c.Stores[i][0], Unlead: currUnlead, Diesel: currDiesel})
		}
	}

	return n, nil
}

func main() {
	conf := flag.String("config", "config.yaml", "location of config file")
	flag.Parse()

	c := getConfig(*conf)

	db, err := gorm.Open(sqlite.Open(c.Db), &gorm.Config{})
	if err != nil {
		notify(fmt.Sprintf("error opening sqlite database: %s", err), c.AlertUrl)
		return
	}

	db.AutoMigrate(&Store{})

	sd, err := getStoreData(c.Stores, c)

	if c.Debug {
		for i := range sd {
			sd[i]["unlead"] = rand.Float32() * 10
			sd[i]["diesel"] = rand.Float32() * 10
		}
	}

	n, err := priceCheck(sd, db, c)
	if err != nil {
		notify(fmt.Sprintf("error checking price: %s", err), c.AlertUrl)
		return
	}
	notifyList(n, c)
}
