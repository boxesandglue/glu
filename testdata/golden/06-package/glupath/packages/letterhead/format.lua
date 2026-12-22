-- A module of the letterhead package. require("format") in the package
-- finds it in the package directory first, so its name does not have to
-- differ from modules of other packages.
return {
  sender = function(company, city)
    return company .. " · " .. city
  end,
}
