package utility

import (
	"errors"
	"fmt"
	"strings"
	"time"
	_ "time/tzdata"

	"gobot/internal/bot"
	"gobot/internal/database"
	"gobot/internal/helpers"

	"github.com/bwmarrin/discordgo"
)

type TimezoneCmd struct{}

func (c *TimezoneCmd) Name() string      { return "tz" }
func (c *TimezoneCmd) Aliases() []string { return []string{"timezone"} }
func (c *TimezoneCmd) Category() string  { return "Utility" }
func (c *TimezoneCmd) Description() string {
	return "Shows your current time, or someone else's, in their configured timezone."
}
func (c *TimezoneCmd) Usage() string   { return "[set <city> | @user]" }
func (c *TimezoneCmd) Example() string { return "set london" }

func (c *TimezoneCmd) Execute(ctx *bot.Context) error {
	author := ctx.Message.Author
	args := ctx.Args

	if len(args) > 0 && strings.EqualFold(args[0], "set") {
		return c.saveTimezone(ctx, strings.Join(args[1:], " "))
	}

	if len(ctx.Message.Mentions) > 0 {
		return c.showTimezone(ctx, ctx.Message.Mentions[0])
	}

	if len(args) > 0 {
		return c.saveTimezone(ctx, strings.Join(args, " "))
	}

	return c.showTimezone(ctx, author)
}

func (c *TimezoneCmd) saveTimezone(ctx *bot.Context, city string) error {
	city = strings.TrimSpace(city)
	if city == "" {
		return ctx.SendError(fmt.Sprintf("Usage: `%stz set <city>` — for example `%stz set london`.", ctx.Prefix, ctx.Prefix))
	}

	loc, canonical, err := resolveTimezone(city)
	if err != nil {
		return ctx.SendError(fmt.Sprintf("%s\nTry a city like `london`, a US state like `illinois`, or an IANA zone like `Europe/London`.", err.Error()))
	}

	if err := ctx.DB.SetUserTimezone(ctx.Message.Author.ID, canonical); err != nil {
		return ctx.SendError(fmt.Sprintf("Failed to save your timezone: %v", err))
	}

	now := time.Now().In(loc)
	embed := &discordgo.MessageEmbed{
		Description: fmt.Sprintf("⏰ Saved your timezone as **%s**.\nYour current time is **%s**.", canonical, now.Format("January 2, 03:04 PM")),
		Color:       helpers.ColorDefault,
	}
	_, err = ctx.ReplyEmbed(embed)
	return err
}

func (c *TimezoneCmd) showTimezone(ctx *bot.Context, target *discordgo.User) error {
	if target == nil {
		target = ctx.Message.Author
	}

	tzName, err := ctx.DB.GetUserTimezone(target.ID)
	if err != nil {
		if errors.Is(err, database.ErrNotFound) {
			if target.ID == ctx.Message.Author.ID {
				return ctx.SendError(fmt.Sprintf("You haven't set a timezone yet. Use `%stz set london` to set one.", ctx.Prefix))
			}
			return ctx.SendError(fmt.Sprintf("**%s** hasn't set a timezone yet.", target.Username))
		}
		return ctx.SendError(fmt.Sprintf("Failed to look up the timezone: %v", err))
	}

	loc, err := time.LoadLocation(tzName)
	if err != nil {
		if target.ID == ctx.Message.Author.ID {
			return ctx.SendError(fmt.Sprintf("Your saved timezone (`%s`) is no longer valid. Set it again with `%stz set london`.", tzName, ctx.Prefix))
		}
		return ctx.SendError(fmt.Sprintf("**%s** has an invalid timezone saved (`%s`).", target.Username, tzName))
	}

	now := time.Now().In(loc)
	formatted := now.Format("January 2, 03:04 PM")

	description := fmt.Sprintf("⏰ %s: Your current time is **%s**", ctx.Message.Author.Mention(), formatted)
	if target.ID != ctx.Message.Author.ID {
		description = fmt.Sprintf("⏰ %s: %s's current time is **%s**", ctx.Message.Author.Mention(), target.Mention(), formatted)
	}

	embed := &discordgo.MessageEmbed{
		Description: description,
		Color:       helpers.ColorDefault,
	}
	_, err = ctx.ReplyEmbed(embed)
	return err
}

// resolveTimezone accepts an IANA zone name ("Europe/London") or a city name
// ("london", "new york") and returns a loaded location with its canonical name.
func resolveTimezone(input string) (*time.Location, string, error) {
	clean := strings.TrimSpace(input)
	if clean == "" {
		return nil, "", errors.New("No timezone given.")
	}

	if loc, err := time.LoadLocation(clean); err == nil {
		return loc, loc.String(), nil
	}

	if strings.Contains(clean, "/") {
		if loc, err := time.LoadLocation(canonicalZoneName(clean)); err == nil {
			return loc, loc.String(), nil
		}
	}

	key := normalizeCity(clean)
	if zone, ok := cityTimezones[key]; ok {
		return loadZone(clean, zone)
	}
	if zone, ok := usStateZone(key); ok {
		return loadZone(clean, zone)
	}

	return nil, "", fmt.Errorf("I don't know the timezone for `%s`.", clean)
}

func loadZone(input, zone string) (*time.Location, string, error) {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, "", fmt.Errorf("I couldn't load the timezone for `%s`.", input)
	}
	return loc, loc.String(), nil
}

// usStateZone resolves a US state name or abbreviation, including a
// "city, state" input whose city on its own would be ambiguous, such as
// "springfield, illinois". The longest matching state name wins so multi-word
// states take priority over a bare trailing word.
func usStateZone(key string) (string, bool) {
	if key == "" {
		return "", false
	}
	if zone, ok := usStateTimezones[key]; ok {
		return zone, true
	}

	bestName, bestZone := "", ""
	for name, zone := range usStateTimezones {
		if strings.HasSuffix(key, " "+name) && len(name) > len(bestName) {
			bestName, bestZone = name, zone
		}
	}
	if bestName != "" {
		return bestZone, true
	}
	return "", false
}

func normalizeCity(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	name = strings.NewReplacer("-", " ", "_", " ", ".", " ", ",", " ", "'", "", "’", "").Replace(name)
	return strings.Join(strings.Fields(name), " ")
}

// canonicalZoneName fixes casing for hand-typed IANA names such as
// "europe/london" while keeping underscores and existing capitals intact.
func canonicalZoneName(name string) string {
	segments := strings.Split(strings.Trim(name, "/"), "/")
	for i, segment := range segments {
		parts := strings.Split(segment, "_")
		for j, part := range parts {
			if part == "" {
				continue
			}
			parts[j] = strings.ToUpper(part[:1]) + part[1:]
		}
		segments[i] = strings.Join(parts, "_")
	}
	return strings.Join(segments, "/")
}

// usStateTimezones maps US states, DC and Puerto Rico to their principal
// timezone. States that span several zones use the zone of their capital or
// largest city; a "city, state" input also resolves through this table.
var usStateTimezones = map[string]string{
	"alabama": "America/Chicago", "al": "America/Chicago",
	"alaska": "America/Anchorage", "ak": "America/Anchorage",
	"arizona": "America/Phoenix", "az": "America/Phoenix",
	"arkansas": "America/Chicago", "ar": "America/Chicago",
	"california": "America/Los_Angeles", "ca": "America/Los_Angeles",
	"colorado": "America/Denver", "co": "America/Denver",
	"connecticut": "America/New_York", "ct": "America/New_York",
	"delaware": "America/New_York", "de": "America/New_York",
	"district of columbia": "America/New_York", "dc": "America/New_York",
	"florida": "America/New_York", "fl": "America/New_York",
	"georgia": "America/New_York", "ga": "America/New_York",
	"hawaii": "Pacific/Honolulu", "hi": "Pacific/Honolulu",
	"idaho": "America/Boise", "id": "America/Boise",
	"illinois": "America/Chicago", "il": "America/Chicago",
	"indiana": "America/Indiana/Indianapolis", "in": "America/Indiana/Indianapolis",
	"iowa": "America/Chicago", "ia": "America/Chicago",
	"kansas": "America/Chicago", "ks": "America/Chicago",
	"kentucky": "America/New_York", "ky": "America/New_York",
	"louisiana": "America/Chicago", "la": "America/Chicago",
	"maine": "America/New_York", "me": "America/New_York",
	"maryland": "America/New_York", "md": "America/New_York",
	"massachusetts": "America/New_York", "ma": "America/New_York",
	"michigan": "America/Detroit", "mi": "America/Detroit",
	"minnesota": "America/Chicago", "mn": "America/Chicago",
	"mississippi": "America/Chicago", "ms": "America/Chicago",
	"missouri": "America/Chicago", "mo": "America/Chicago",
	"montana": "America/Denver", "mt": "America/Denver",
	"nebraska": "America/Chicago", "ne": "America/Chicago",
	"nevada": "America/Los_Angeles", "nv": "America/Los_Angeles",
	"new hampshire": "America/New_York", "nh": "America/New_York",
	"new jersey": "America/New_York", "nj": "America/New_York",
	"new mexico": "America/Denver", "nm": "America/Denver",
	"new york": "America/New_York", "ny": "America/New_York",
	"north carolina": "America/New_York", "nc": "America/New_York",
	"north dakota": "America/Chicago", "nd": "America/Chicago",
	"ohio": "America/New_York", "oh": "America/New_York",
	"oklahoma": "America/Chicago", "ok": "America/Chicago",
	"oregon": "America/Los_Angeles", "or": "America/Los_Angeles",
	"pennsylvania": "America/New_York", "pa": "America/New_York",
	"puerto rico": "America/Puerto_Rico", "pr": "America/Puerto_Rico",
	"rhode island": "America/New_York", "ri": "America/New_York",
	"south carolina": "America/New_York", "sc": "America/New_York",
	"south dakota": "America/Chicago", "sd": "America/Chicago",
	"tennessee": "America/Chicago", "tn": "America/Chicago",
	"texas": "America/Chicago", "tx": "America/Chicago",
	"utah": "America/Denver", "ut": "America/Denver",
	"vermont": "America/New_York", "vt": "America/New_York",
	"virginia": "America/New_York", "va": "America/New_York",
	"washington": "America/Los_Angeles", "wa": "America/Los_Angeles",
	"west virginia": "America/New_York", "wv": "America/New_York",
	"wisconsin": "America/Chicago", "wi": "America/Chicago",
	"wyoming": "America/Denver", "wy": "America/Denver",
}

var cityTimezones = map[string]string{
	// Europe
	"london": "Europe/London", "manchester": "Europe/London", "birmingham": "Europe/London",
	"liverpool": "Europe/London", "leeds": "Europe/London", "sheffield": "Europe/London",
	"bristol": "Europe/London", "newcastle": "Europe/London", "nottingham": "Europe/London",
	"leicester": "Europe/London", "southampton": "Europe/London", "brighton": "Europe/London",
	"coventry": "Europe/London", "hull": "Europe/London", "plymouth": "Europe/London",
	"reading": "Europe/London", "oxford": "Europe/London", "cambridge": "Europe/London",
	"york": "Europe/London", "bath": "Europe/London", "exeter": "Europe/London",
	"norwich": "Europe/London", "ipswich": "Europe/London", "swansea": "Europe/London",
	"cardiff": "Europe/London", "belfast": "Europe/London", "glasgow": "Europe/London",
	"edinburgh": "Europe/London", "aberdeen": "Europe/London", "dundee": "Europe/London",
	"inverness": "Europe/London", "dublin": "Europe/Dublin", "cork": "Europe/Dublin",
	"paris": "Europe/Paris", "lyon": "Europe/Paris", "marseille": "Europe/Paris",
	"toulouse": "Europe/Paris", "nice": "Europe/Paris", "bordeaux": "Europe/Paris",
	"lille": "Europe/Paris", "nantes": "Europe/Paris", "strasbourg": "Europe/Paris",
	"berlin": "Europe/Berlin", "hamburg": "Europe/Berlin", "munich": "Europe/Berlin",
	"frankfurt": "Europe/Berlin", "cologne": "Europe/Berlin", "stuttgart": "Europe/Berlin",
	"dusseldorf": "Europe/Berlin", "leipzig": "Europe/Berlin", "dresden": "Europe/Berlin",
	"hanover": "Europe/Berlin", "nuremberg": "Europe/Berlin", "madrid": "Europe/Madrid",
	"barcelona": "Europe/Madrid", "valencia": "Europe/Madrid", "seville": "Europe/Madrid",
	"malaga": "Europe/Madrid", "bilbao": "Europe/Madrid", "cordoba spain": "Europe/Madrid",
	"lisbon": "Europe/Lisbon", "porto": "Europe/Lisbon", "rome": "Europe/Rome",
	"milan": "Europe/Rome", "naples": "Europe/Rome", "turin": "Europe/Rome",
	"florence": "Europe/Rome", "venice": "Europe/Rome", "bologna": "Europe/Rome",
	"palermo": "Europe/Rome", "amsterdam": "Europe/Amsterdam", "rotterdam": "Europe/Amsterdam",
	"brussels": "Europe/Brussels", "antwerp": "Europe/Brussels", "vienna": "Europe/Vienna",
	"zurich": "Europe/Zurich", "geneva": "Europe/Zurich", "stockholm": "Europe/Stockholm",
	"gothenburg": "Europe/Stockholm", "oslo": "Europe/Oslo", "bergen": "Europe/Oslo",
	"copenhagen": "Europe/Copenhagen", "helsinki": "Europe/Helsinki", "reykjavik": "Atlantic/Reykjavik",
	"tallinn": "Europe/Tallinn", "riga": "Europe/Riga", "vilnius": "Europe/Vilnius",
	"warsaw": "Europe/Warsaw", "krakow": "Europe/Warsaw", "prague": "Europe/Prague",
	"bratislava": "Europe/Bratislava", "budapest": "Europe/Budapest", "athens": "Europe/Athens",
	"bucharest": "Europe/Bucharest", "sofia": "Europe/Sofia", "belgrade": "Europe/Belgrade",
	"zagreb": "Europe/Zagreb", "sarajevo": "Europe/Sarajevo", "skopje": "Europe/Skopje",
	"tirana": "Europe/Tirane", "ljubljana": "Europe/Ljubljana", "kyiv": "Europe/Kyiv",
	"kiev": "Europe/Kyiv", "moscow": "Europe/Moscow", "minsk": "Europe/Minsk",
	"istanbul": "Europe/Istanbul", "ankara": "Europe/Istanbul", "izmir": "Europe/Istanbul",

	// Middle East and Africa
	"dubai": "Asia/Dubai", "abu dhabi": "Asia/Dubai", "doha": "Asia/Qatar",
	"riyadh": "Asia/Riyadh", "jeddah": "Asia/Riyadh", "tehran": "Asia/Tehran",
	"baghdad": "Asia/Baghdad", "tel aviv": "Asia/Jerusalem", "jerusalem": "Asia/Jerusalem",
	"beirut": "Asia/Beirut", "amman": "Asia/Amman", "cairo": "Africa/Cairo",
	"casablanca": "Africa/Casablanca", "tunis": "Africa/Tunis", "algiers": "Africa/Algiers",
	"lagos": "Africa/Lagos", "abuja": "Africa/Lagos", "nairobi": "Africa/Nairobi",
	"accra": "Africa/Accra", "johannesburg": "Africa/Johannesburg", "cape town": "Africa/Johannesburg",
	"durban": "Africa/Johannesburg", "addis ababa": "Africa/Addis_Ababa",
	"dar es salaam": "Africa/Dar_es_Salaam", "kampala": "Africa/Kampala",
	"kinshasa": "Africa/Kinshasa", "khartoum": "Africa/Khartoum", "luanda": "Africa/Luanda",
	"harare": "Africa/Harare",

	// Asia
	"karachi": "Asia/Karachi", "lahore": "Asia/Karachi", "islamabad": "Asia/Karachi",
	"delhi": "Asia/Kolkata", "new delhi": "Asia/Kolkata", "mumbai": "Asia/Kolkata",
	"bangalore": "Asia/Kolkata", "bengaluru": "Asia/Kolkata", "chennai": "Asia/Kolkata",
	"kolkata": "Asia/Kolkata", "hyderabad": "Asia/Kolkata", "pune": "Asia/Kolkata",
	"dhaka": "Asia/Dhaka", "kathmandu": "Asia/Kathmandu", "colombo": "Asia/Colombo",
	"bangkok": "Asia/Bangkok", "hanoi": "Asia/Ho_Chi_Minh", "ho chi minh": "Asia/Ho_Chi_Minh",
	"phnom penh": "Asia/Phnom_Penh", "yangon": "Asia/Yangon", "kuala lumpur": "Asia/Kuala_Lumpur",
	"singapore": "Asia/Singapore", "jakarta": "Asia/Jakarta", "manila": "Asia/Manila",
	"hong kong": "Asia/Hong_Kong", "macau": "Asia/Macau", "taipei": "Asia/Taipei",
	"shanghai": "Asia/Shanghai", "beijing": "Asia/Shanghai", "shenzhen": "Asia/Shanghai",
	"guangzhou": "Asia/Shanghai", "chengdu": "Asia/Shanghai", "seoul": "Asia/Seoul",
	"tokyo": "Asia/Tokyo", "osaka": "Asia/Tokyo", "kyoto": "Asia/Tokyo",
	"sapporo": "Asia/Tokyo", "ulaanbaatar": "Asia/Ulaanbaatar", "almaty": "Asia/Almaty",
	"tashkent": "Asia/Tashkent", "baku": "Asia/Baku", "tbilisi": "Asia/Tbilisi",
	"yerevan": "Asia/Yerevan",

	// Oceania
	"perth": "Australia/Perth", "adelaide": "Australia/Adelaide", "darwin": "Australia/Darwin",
	"brisbane": "Australia/Brisbane", "melbourne": "Australia/Melbourne", "sydney": "Australia/Sydney",
	"hobart": "Australia/Hobart", "canberra": "Australia/Sydney", "auckland": "Pacific/Auckland",
	"wellington": "Pacific/Auckland", "christchurch": "Pacific/Auckland", "fiji": "Pacific/Fiji",
	"honolulu": "Pacific/Honolulu",

	// United States and Canada
	"springfield": "America/Chicago", "washington state": "America/Los_Angeles",
	"new york": "America/New_York", "nyc": "America/New_York", "boston": "America/New_York",
	"philadelphia": "America/New_York", "baltimore": "America/New_York", "washington": "America/New_York",
	"washington dc": "America/New_York", "atlanta": "America/New_York", "miami": "America/New_York",
	"orlando": "America/New_York", "tampa": "America/New_York", "charlotte": "America/New_York",
	"pittsburgh": "America/New_York", "cleveland": "America/New_York", "detroit": "America/New_York",
	"columbus": "America/New_York", "indianapolis": "America/Indiana/Indianapolis",
	"raleigh": "America/New_York", "richmond": "America/New_York", "buffalo": "America/New_York",
	"chicago": "America/Chicago", "houston": "America/Chicago", "dallas": "America/Chicago",
	"austin": "America/Chicago", "san antonio": "America/Chicago", "new orleans": "America/Chicago",
	"oklahoma city": "America/Chicago", "kansas city": "America/Chicago", "st louis": "America/Chicago",
	"minneapolis": "America/Chicago", "milwaukee": "America/Chicago", "memphis": "America/Chicago",
	"nashville": "America/Chicago", "des moines": "America/Chicago", "omaha": "America/Chicago",
	"denver": "America/Denver", "salt lake city": "America/Denver", "albuquerque": "America/Denver",
	"boise": "America/Boise", "phoenix": "America/Phoenix", "tucson": "America/Phoenix",
	"las vegas": "America/Los_Angeles", "los angeles": "America/Los_Angeles", "la": "America/Los_Angeles",
	"san francisco": "America/Los_Angeles", "san diego": "America/Los_Angeles",
	"san jose": "America/Los_Angeles", "sacramento": "America/Los_Angeles",
	"seattle": "America/Los_Angeles", "portland": "America/Los_Angeles", "anchorage": "America/Anchorage",
	"fairbanks": "America/Anchorage", "toronto": "America/Toronto", "ottawa": "America/Toronto",
	"montreal": "America/Toronto", "quebec": "America/Toronto", "hamilton": "America/Toronto",
	"winnipeg": "America/Winnipeg", "calgary": "America/Edmonton", "edmonton": "America/Edmonton",
	"vancouver": "America/Vancouver", "victoria": "America/Vancouver", "halifax": "America/Halifax",
	"st johns": "America/St_Johns", "regina": "America/Regina", "saskatoon": "America/Regina",

	// Latin America and the Caribbean
	"mexico city": "America/Mexico_City", "guadalajara": "America/Mexico_City",
	"monterrey": "America/Monterrey", "cancun": "America/Cancun", "tijuana": "America/Tijuana",
	"guatemala": "America/Guatemala", "san salvador": "America/El_Salvador",
	"tegucigalpa": "America/Tegucigalpa", "managua": "America/Managua",
	"san jose costa rica": "America/Costa_Rica", "panama": "America/Panama",
	"havana": "America/Havana", "kingston": "America/Jamaica", "santo domingo": "America/Santo_Domingo",
	"san juan": "America/Puerto_Rico", "caracas": "America/Caracas", "bogota": "America/Bogota",
	"quito": "America/Guayaquil", "lima": "America/Lima", "la paz": "America/La_Paz",
	"santiago": "America/Santiago", "santiago de chile": "America/Santiago",
	"montevideo": "America/Montevideo", "asuncion": "America/Asuncion",
	"buenos aires": "America/Argentina/Buenos_Aires", "cordoba": "America/Argentina/Cordoba",
	"sao paulo": "America/Sao_Paulo", "rio de janeiro": "America/Sao_Paulo", "rio": "America/Sao_Paulo",
	"brasilia": "America/Sao_Paulo", "salvador": "America/Bahia", "recife": "America/Recife",
	"fortaleza": "America/Fortaleza", "curitiba": "America/Sao_Paulo",
	"porto alegre": "America/Sao_Paulo", "manaus": "America/Manaus",
}
