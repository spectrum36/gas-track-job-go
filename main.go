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
	"strings"
	"sync"
	"time"
)

type Store struct {
	gorm.Model
	True     int
	Unleaded float32
	Diesel   float32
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
	Wg       *sync.WaitGroup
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

func notify(msg string, url string, client http.Client) {
	req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader(msg))
	client.Do(req)
}

func notifyGo(msg string, url string, client http.Client, c Cfg) {
	defer c.Wg.Done()
	req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader(msg))
	client.Do(req)
}

func notifyList(n []Notify, client http.Client, c Cfg) {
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
		c.Wg.Add(1)
		go notifyGo(m, url, client, c)
	}
}

func check(st Store, s int, k float32, t float32, f float32, fl string, db *gorm.DB, ch chan Notify, c Cfg) {
	defer c.Wg.Done()

	fmt.Printf("%d %s: \n  kwik:   %.3f\n  stored: %.3f\n\n", st.True, fl, k, t)
	var i string

	if k != t && k >= f {
		if k < t {
			i = "lower"
		} else if k > t {
			i = "raise"
		}

		if !c.Debug {
			db.Model(&st).Update(fl, k)
		}
		ch <- Notify{Store: s, Inst: i, Fuel: fl, Price: k}
	}
}

func price(t int, p [2]float32, ch chan Notify, db *gorm.DB, c Cfg) {
	defer c.Wg.Done()
	var store Store
	result := db.Where("true = ?", t).Limit(1).Find(&store)

	if result.RowsAffected > 0 {
		c.Wg.Add(2)

		go check(store, t, p[0], store.Unleaded, c.UFloor, "unleaded", db, ch, c)
		go check(store, t, p[1], store.Diesel, c.DFloor, "diesel", db, ch, c)
	} else {
		fmt.Println("added shit")
		db.Create(&Store{True: t, Unleaded: p[0], Diesel: p[1]})
	}

}

func priceCheck(k int, t []int, ch chan Notify, db *gorm.DB, client http.Client, c Cfg) {
	defer c.Wg.Done()
	var p StoreData

	url := fmt.Sprintf("https://api.kwiktrip.com/api/location/store/information/%d", k)
	req, _ := http.NewRequest(http.MethodGet, url, nil) 

	r, err := client.Do(req)
	if r.StatusCode != http.StatusOK {
		notify("error grabbing store data", c.AlertUrl, client)
	}
	if err != nil {
		panic(err)
	}

	err = json.NewDecoder(r.Body).Decode(&p)

	var prices [2]float32

	for j := range p.Data {
		switch {
		case strings.Contains(p.Data[j].Name, "DIESEL #2"):
			prices[1] = p.Data[j].Price
		case strings.Contains(p.Data[j].Name, "UNLEADED 87"):
			prices[0] = p.Data[j].Price
		}
	}

	if c.Debug {
		for i := range(prices) {
			prices[i] = rand.Float32() * 10
		}
	}

	for _, i := range t {
		c.Wg.Add(1)
		go price(i, prices, ch, db, c)
	}
}

func main() {
	var n []Notify	

	client := http.Client{
		Timeout: 10 * time.Second,
	}

	conf := flag.String("config", "config.yaml", "location of config file")
	flag.Parse()

	c := getConfig(*conf)

	c.Wg = &sync.WaitGroup{}

	ch := make(chan Notify, len(c.Stores))

	db, err := gorm.Open(sqlite.Open(c.Db), &gorm.Config{})
	if err != nil {
		panic(err)
	}

	db.AutoMigrate(&Store{})

	l := make(map[int][]int)

	for _, i := range c.Stores {
		_, ok := l[i[1]]
		switch {
		case ok: 
			l[i[1]] = append(l[i[1]], i[0])
		default:
			l[i[1]] = []int{i[0]}
		}
	}
	
	for k, v := range l {
		c.Wg.Add(1)
		go priceCheck(k, v, ch, db, client, c)
	}

	go func() {
		c.Wg.Wait()
		close(ch)
	}()

	for i := range ch {
		n = append(n, i)
	}

	notifyList(n, client, c)

	c.Wg.Wait()
}
